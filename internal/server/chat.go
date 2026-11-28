package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/JoshTeperman/interview-project-agent/internal/agent"
	"github.com/JoshTeperman/interview-project-agent/internal/chat"
)

// maxChatBody allows MAX_MESSAGE_CHARS of multi-byte text plus JSON overhead.
const maxChatBody = 64 << 10

// heartbeat keeps proxies (Tailscale Funnel) from closing an idle event stream.
const heartbeat = 15 * time.Second

// EnableChat registers the protected chat routes (R4, R11). projectName is
// shown in the UI header; starters are the snapshot's starter questions.
func (s *Server) EnableChat(c *chat.Service, projectName string, starters []string) {
	s.chat = c
	s.projectName = projectName
	if starters == nil {
		starters = []string{}
	}
	s.Protected.HandleFunc("GET /api/starters", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"starter_questions": starters})
	})
	s.Protected.HandleFunc("POST /api/chat", s.handleChat)
	s.Protected.HandleFunc("POST /api/chat/stream", s.handleChatStream)
	s.Protected.HandleFunc("GET /api/chat/history", s.handleHistory)
	s.Protected.HandleFunc("POST /api/chat/new", s.handleNewConversation)
}

// sessionKey identifies a session to the chat service without handing it the cookie value.
func sessionKey(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

type chatRequest struct {
	Message string `json:"message"`
}

func (s *Server) chatInput(w http.ResponseWriter, r *http.Request) (token string, req chat.Request, ok bool) {
	token, sess, _ := SessionFrom(r.Context())
	var body chatRequest
	if !decodeJSON(w, r, &body, maxChatBody) {
		return "", chat.Request{}, false
	}
	return token, chat.Request{SessionKey: sessionKey(token), Email: sess.Email, IP: s.clientIP(r), Message: body.Message}, true
}

// handleChat answers one question as a single JSON response.
func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	token, req, ok := s.chatInput(w, r)
	if !ok {
		return
	}
	ans, err := s.chat.Ask(r.Context(), req, chat.Hooks{UseTurn: func() bool { return s.auth.UseTurn(token) }})
	if err != nil {
		status, code, msg, retry := chatError(err)
		writeChatError(w, status, code, msg, retry)
		return
	}
	writeJSON(w, http.StatusOK, chatResponse(ans, s.turnsRemaining(token)))
}

// handleChatStream answers one question as Server-Sent Events (S-D12, U3).
//
// Rejections before the question is accepted (validation, limits, busy, turn
// cap) are ordinary JSON error responses. Once accepted, the response is
// text/event-stream with these events, in order:
//
//	start   {"conversation_reset": bool}
//	step    {"tool", "target", "error"?}      zero or more, as each tool call finishes
//	answer  the same body as POST /api/chat    or
//	error   {"error", "message"}
//
// A comment line is sent every 15 seconds while the model works.
func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request) {
	token, req, ok := s.chatInput(w, r)
	if !ok {
		return
	}
	es := &eventStream{w: w, rc: http.NewResponseController(w)}
	ctx, stop := context.WithCancel(r.Context())
	defer func() { stop(); es.wg.Wait() }() // no writes after the handler returns

	ans, err := s.chat.Ask(ctx, req, chat.Hooks{
		UseTurn: func() bool { return s.auth.UseTurn(token) },
		OnStart: func(reset bool) {
			es.open()
			es.send("start", map[string]any{"conversation_reset": reset})
			es.wg.Add(1)
			go es.heartbeat(ctx)
		},
		OnStep: func(st agent.Step) { es.send("step", st) },
	})
	status, code, msg, retry := chatError(err)
	switch {
	case !es.opened() && err != nil:
		writeChatError(w, status, code, msg, retry)
	case err != nil:
		es.send("error", map[string]any{"error": code, "message": msg})
	default:
		es.send("answer", chatResponse(ans, s.turnsRemaining(token)))
	}
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	token, _, _ := SessionFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"exchanges": s.chat.History(sessionKey(token)), "turns_remaining": s.turnsRemaining(token),
	})
}

// handleNewConversation drops the session's conversation and history. It
// doesn't refund turns.
func (s *Server) handleNewConversation(w http.ResponseWriter, r *http.Request) {
	token, _, _ := SessionFrom(r.Context())
	s.chat.Forget(sessionKey(token))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "turns_remaining": s.turnsRemaining(token)})
}

// chatError maps chat errors to an HTTP status, an error code, and a message
// for the UI (U2). Upstream error text never reaches the client.
func chatError(err error) (status int, code, msg string, retry time.Duration) {
	var rl *chat.RateLimitedError
	switch {
	case err == nil:
		return http.StatusOK, "", "", 0
	case errors.Is(err, chat.ErrEmpty):
		return http.StatusBadRequest, "empty_message", "Type a question first.", 0
	case errors.Is(err, chat.ErrTooLong):
		return http.StatusBadRequest, "message_too_long", "That question is too long. Please shorten it.", 0
	case errors.As(err, &rl):
		return http.StatusTooManyRequests, "rate_limited", "You're asking faster than the limit allows. Please wait a moment.", rl.RetryAfter
	case errors.Is(err, chat.ErrBusy):
		return http.StatusConflict, "busy", "Still answering your last question. Wait for it to finish.", 0
	case errors.Is(err, chat.ErrTurnCap):
		return http.StatusForbidden, "turn_cap_reached", "This session has used all its questions. Sign in again later or contact the candidate.", 0
	case errors.Is(err, chat.ErrContextFull):
		return http.StatusUnprocessableEntity, "conversation_full", "That question needs more context than the model allows. Try a narrower question.", 0
	case errors.Is(err, chat.ErrRefused):
		return http.StatusUnprocessableEntity, "model_refused", "The model declined to answer that question.", 0
	case errors.Is(err, chat.ErrTimeout):
		return http.StatusGatewayTimeout, "llm_timeout", "The model took too long to answer. Please try again.", 0
	default:
		return http.StatusBadGateway, "llm_error", "The model service had a problem. Please try again in a minute.", 0
	}
}

func writeChatError(w http.ResponseWriter, status int, code, msg string, retry time.Duration) {
	if status == http.StatusTooManyRequests {
		writeRateLimited(w, retry)
		return
	}
	writeError(w, status, code, msg)
}

func (s *Server) turnsRemaining(token string) int {
	sess, ok := s.auth.Session(token)
	if !ok {
		return 0
	}
	return max(0, s.cfg.SessionTurnCap-sess.Turns)
}

func chatResponse(a chat.Answer, remaining int) map[string]any {
	t := a.Turn
	steps := t.Steps
	if steps == nil {
		steps = []agent.Step{}
	}
	sources := t.Sources
	if sources == nil {
		sources = []string{}
	}
	return map[string]any{
		"answer": t.Answer, "sources": sources, "steps": steps, "cap_hit": t.CapHit,
		"truncated": t.Truncated, "turns_remaining": remaining, "conversation_reset": a.ConversationReset,
	}
}

// eventStream writes Server-Sent Events. It is safe for concurrent use.
type eventStream struct {
	mu     sync.Mutex
	w      http.ResponseWriter
	rc     *http.ResponseController
	isOpen bool
	wg     sync.WaitGroup
}

func (e *eventStream) open() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.isOpen {
		return
	}
	h := e.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	e.w.WriteHeader(http.StatusOK)
	e.isOpen = true
	e.rc.Flush()
}

func (e *eventStream) opened() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.isOpen
}

func (e *eventStream) send(event string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.isOpen {
		return
	}
	fmt.Fprintf(e.w, "event: %s\ndata: %s\n\n", event, b)
	e.rc.Flush()
}

func (e *eventStream) heartbeat(ctx context.Context) {
	defer e.wg.Done()
	t := time.NewTicker(heartbeat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.mu.Lock()
			fmt.Fprint(e.w, ": ping\n\n")
			e.rc.Flush()
			e.mu.Unlock()
		}
	}
}
