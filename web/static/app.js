// Project Q&A chat (S-D12, U1-U3). Vanilla JS, no build step.
// Model output is untrusted: it is rendered by building DOM nodes with textContent,
// never with innerHTML.
"use strict";

const $ = (id) => document.getElementById(id);
const thread = $("thread");
const empty = $("empty");
const form = $("composer");
const input = $("question");
const sendBtn = $("send");
const banner = $("banner");
const turnsEl = $("turns");
const announcer = $("announcer");
const counter = $("counter");
const maxChars = Number(input.getAttribute("maxlength")) || 2000;

let busy = false;
let locked = false; // turn cap reached: no more questions this session
let cooldown = null; // rate-limit countdown timer

function el(tag, cls, text) {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text !== undefined) n.textContent = text;
  return n;
}

function announce(msg) {
  announcer.textContent = "";
  window.setTimeout(() => { announcer.textContent = msg; }, 50);
}

function setTurns(n) {
  if (typeof n !== "number") return;
  // "38 questions left"; phones hide the middle word: "38 left".
  turnsEl.replaceChildren(document.createTextNode(`${n}`), el("span", "turns-long", ` question${n === 1 ? "" : "s"}`), document.createTextNode(" left"));
  turnsEl.setAttribute("aria-label", `${n} question${n === 1 ? "" : "s"} left`);
  if (n <= 0) lock();
}

function updateControls() {
  const disabled = busy || locked || cooldown !== null;
  sendBtn.disabled = disabled;
  sendBtn.classList.toggle("is-busy", busy);
  if (busy) sendBtn.setAttribute("aria-label", "Waiting for the answer");
  else sendBtn.removeAttribute("aria-label");
  input.disabled = locked;
  $("new-chat").disabled = busy;
  document.querySelectorAll(".starter").forEach((b) => { b.disabled = disabled; });
}

function showBanner(msg, warn) {
  banner.textContent = msg;
  banner.className = warn ? "banner banner-warn" : "banner";
  banner.hidden = false;
}

function hideBanner() { banner.hidden = true; banner.textContent = ""; }

function lock() {
  locked = true;
  showBanner("This session has used all its questions. Sign in again later or contact the candidate.");
  updateControls();
}

function startCooldown(seconds, message) {
  let left = Math.max(1, Math.ceil(seconds));
  const tick = () => {
    if (left <= 0) {
      window.clearInterval(cooldown);
      cooldown = null;
      hideBanner();
      updateControls();
      return;
    }
    showBanner(`${message} You can ask again in ${left}s.`, true);
    left -= 1;
  };
  if (cooldown) window.clearInterval(cooldown);
  cooldown = window.setInterval(tick, 1000);
  tick();
  updateControls();
}

function syncEmptyState() {
  empty.hidden = thread.children.length > 0;
}

// --- Safe Markdown subset -------------------------------------------------

const decisionRe = /\b(?:[A-Z0-9]{1,8}-)+D\d{1,3}\b/;
const fileRe = /^[\w.\-/]+\.[A-Za-z0-9]{1,8}(?::\d+(?:-\d+)?(?:,\s*\d+(?:-\d+)?)*)?$/;

function cite(text, kind) {
  const n = el("span", `cite cite-${kind}`, text);
  n.title = kind === "file" ? "Snapshot file" : "Decision";
  return n;
}

// inline renders code spans, bold, italics, and decision IDs into parent.
function inline(parent, text) {
  const re = /(`[^`]+`)|(\*\*[^*]+\*\*)|(\*[^*\s][^*]*\*)|(\b(?:[A-Z0-9]{1,8}-)+D\d{1,3}\b)/g;
  let last = 0;
  let m;
  while ((m = re.exec(text)) !== null) {
    if (m.index > last) parent.append(document.createTextNode(text.slice(last, m.index)));
    const tok = m[0];
    if (m[1]) {
      const inner = tok.slice(1, -1);
      if (decisionRe.test(inner) && inner.match(decisionRe)[0] === inner) parent.append(cite(inner, "decision"));
      else if (fileRe.test(inner) && (inner.includes("/") || inner.includes(":") || /\.\w+$/.test(inner))) parent.append(cite(inner, "file"));
      else parent.append(el("code", "", inner));
    } else if (m[2]) {
      const b = el("strong");
      inline(b, tok.slice(2, -2));
      parent.append(b);
    } else if (m[3]) {
      const i = el("em");
      inline(i, tok.slice(1, -1));
      parent.append(i);
    } else {
      parent.append(cite(tok, "decision"));
    }
    last = m.index + tok.length;
  }
  if (last < text.length) parent.append(document.createTextNode(text.slice(last)));
  glueBrackets(parent);
}

// glueBrackets moves an opening bracket just before a citation chip, and a
// closing bracket or comma just after it, into a nowrap span with the chip.
function glueBrackets(parent) {
  [...parent.querySelectorAll(":scope > .cite")].forEach((chip) => {
    const before = chip.previousSibling;
    const after = chip.nextSibling;
    const wrap = el("span", "cite-wrap");
    chip.replaceWith(wrap);
    if (before && before.nodeType === Node.TEXT_NODE && /[(\[]$/.test(before.data)) {
      const bracket = before.data.slice(-1);
      before.data = before.data.slice(0, -1);
      wrap.append(document.createTextNode(bracket));
    }
    wrap.append(chip);
    if (after && after.nodeType === Node.TEXT_NODE && /^[)\],.;:]/.test(after.data)) {
      wrap.append(document.createTextNode(after.data[0]));
      after.data = after.data.slice(1);
    }
  });
}

function renderMarkdown(src, container) {
  const lines = String(src).replace(/\r\n?/g, "\n").split("\n");
  let i = 0;
  const isList = (l) => /^\s*([-*•]|\d+[.)])\s+/.test(l);
  const isSpecial = (l) => /^```/.test(l) || /^#{1,6}\s/.test(l) || isList(l) || /^>\s?/.test(l);
  while (i < lines.length) {
    const line = lines[i];
    if (/^\s*$/.test(line)) { i += 1; continue; }
    if (/^```/.test(line)) {
      const code = [];
      i += 1;
      while (i < lines.length && !/^```/.test(lines[i])) { code.push(lines[i]); i += 1; }
      i += 1;
      const pre = el("pre");
      pre.append(el("code", "", code.join("\n")));
      container.append(pre);
      continue;
    }
    let m = /^(#{1,6})\s+(.*)$/.exec(line);
    if (m) {
      const h = el(`h${Math.min(6, m[1].length + 2)}`);
      inline(h, m[2]);
      container.append(h);
      i += 1;
      continue;
    }
    if (isList(line)) {
      const ordered = /^\s*\d+[.)]\s+/.test(line);
      const list = el(ordered ? "ol" : "ul");
      while (i < lines.length && isList(lines[i]) && /^\s*\d+[.)]\s+/.test(lines[i]) === ordered) {
        const li = el("li");
        inline(li, lines[i].replace(/^\s*([-*•]|\d+[.)])\s+/, ""));
        list.append(li);
        i += 1;
      }
      container.append(list);
      continue;
    }
    if (/^>\s?/.test(line)) {
      const quote = el("blockquote");
      const parts = [];
      while (i < lines.length && /^>\s?/.test(lines[i])) { parts.push(lines[i].replace(/^>\s?/, "")); i += 1; }
      inline(quote, parts.join(" "));
      container.append(quote);
      continue;
    }
    const para = [];
    while (i < lines.length && !/^\s*$/.test(lines[i]) && !(para.length && isSpecial(lines[i]))) {
      para.push(lines[i].trim());
      i += 1;
    }
    const p = el("p");
    inline(p, para.join(" "));
    container.append(p);
  }
}

// --- Thread rendering -----------------------------------------------------

function stepText(step) {
  const target = step.target || "";
  switch (step.tool) {
    case "read_file": return ["Read ", target];
    case "list_files": return ["Listed ", target || "/"];
    case "search_files": return ["Searched for ", target];
    default: return [`${step.tool} `, target];
  }
}

function stepItem(step) {
  const li = el("li", step.error ? "step step-error" : "step");
  const [verb, target] = stepText(step);
  const span = el("span");
  span.append(document.createTextNode(verb), el("code", "", target));
  if (step.error) span.append(document.createTextNode(" (not available)"));
  li.append(span);
  return li;
}

function addUser(question) {
  const li = el("li", "msg msg-user");
  li.append(el("span", "visually-hidden", "You asked: "), el("div", "bubble", question));
  thread.append(li);
}

function addDivider() {
  const li = el("li", "divider", "Started a fresh conversation: the previous one was getting long, so earlier questions are no longer in the model's context.");
  li.setAttribute("role", "separator");
  thread.append(li);
}

// addAssistant creates an answer card in its "working" state and returns helpers to fill it.
function addAssistant() {
  const li = el("li", "msg msg-assistant");
  const card = el("article", "card");
  card.setAttribute("aria-label", "Answer");
  card.setAttribute("aria-busy", "true");
  const progress = el("div", "progress");
  const label = el("p", "progress-label");
  label.setAttribute("role", "status");
  const phase = el("span", "phase", "Thinking about your question…");
  const elapsed = el("span", "elapsed");
  elapsed.setAttribute("aria-hidden", "true"); // a ticking number would flood screen readers
  label.append(el("span", "spinner"), phase, elapsed);
  const steps = el("ol", "steps");
  steps.setAttribute("aria-label", "Lookups so far");
  const placeholder = el("div", "placeholder-lines");
  placeholder.setAttribute("aria-hidden", "true");
  for (let i = 0; i < 3; i += 1) placeholder.append(el("span", "shimmer"));
  progress.append(label, steps, placeholder);
  card.append(progress);
  li.append(card);
  thread.append(li);
  li.scrollIntoView({ block: "end", behavior: "smooth" });

  const started = Date.now();
  const timer = window.setInterval(() => {
    const s = Math.round((Date.now() - started) / 1000);
    if (s >= 3) elapsed.textContent = ` · ${s}s`;
  }, 1000);
  const finish = () => { window.clearInterval(timer); card.removeAttribute("aria-busy"); progress.remove(); };

  return {
    step(step) {
      phase.textContent = "Looking through the snapshot…";
      steps.append(stepItem(step));
    },
    answer(data) { finish(); fillAnswer(card, data); },
    error(message, retry) {
      finish();
      card.classList.add("card-error");
      card.append(el("p", "error-text", message));
      if (retry) {
        const b = el("button", "btn btn-ghost", "Try again");
        b.type = "button";
        b.addEventListener("click", () => { li.remove(); retry(); });
        card.append(b);
      }
    },
  };
}

function fillAnswer(card, data) {
  const body = el("div", "answer");
  renderMarkdown(data.answer || "", body);
  card.append(body);
  if (data.cap_hit) card.append(el("p", "note", "This answer hit the lookup limit, so it may be incomplete. Ask a narrower follow-up for more detail."));
  if (data.truncated) card.append(el("p", "note", "This answer was cut off at the length limit."));
  const sources = data.sources || [];
  if (sources.length) {
    const box = el("div", "sources");
    box.append(el("span", "sources-label", "Sources"));
    const ul = el("ul");
    ul.setAttribute("aria-label", "Sources");
    sources.forEach((s) => { const item = el("li"); item.append(cite(s, "file")); ul.append(item); });
    box.append(ul);
    card.append(box);
  }
  const steps = data.steps || [];
  if (steps.length) {
    const d = el("details", "lookups");
    d.append(el("summary", "", `${steps.length} lookup${steps.length === 1 ? "" : "s"}`));
    const ol = el("ol", "steps");
    steps.forEach((s) => ol.append(stepItem(s)));
    d.append(ol);
    card.append(d);
  }
}

function renderExchange(x) {
  if (x.conversation_reset) addDivider();
  addUser(x.question);
  const li = el("li", "msg msg-assistant");
  const card = el("article", "card");
  card.setAttribute("aria-label", "Answer");
  fillAnswer(card, x);
  li.append(card);
  thread.append(li);
}

// --- Talking to the server ------------------------------------------------

async function* sseEvents(response) {
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += value;
    let idx;
    while ((idx = buf.indexOf("\n\n")) >= 0) {
      const raw = buf.slice(0, idx);
      buf = buf.slice(idx + 2);
      let event = "message";
      const data = [];
      for (const line of raw.split("\n")) {
        if (line.startsWith(":")) continue;
        if (line.startsWith("event:")) event = line.slice(6).trim();
        else if (line.startsWith("data:")) data.push(line.slice(5).trimStart());
      }
      if (data.length) yield { event, data: JSON.parse(data.join("\n")) };
    }
  }
}

async function ask(question) {
  question = question.trim();
  if (!question || busy || locked || cooldown) return;
  if (question.length > maxChars) { showBanner("That question is too long. Please shorten it."); return; }
  hideBanner();
  busy = true;
  updateControls();
  addUser(question);
  syncEmptyState();
  const card = addAssistant();
  const retry = () => { thread.lastElementChild && thread.lastElementChild.classList.contains("msg-user") && thread.lastElementChild.remove(); ask(question); };

  try {
    const res = await fetch("/api/chat/stream", {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "text/event-stream" },
      body: JSON.stringify({ message: question }),
    });
    if (res.status === 401) { window.location.replace("/login"); return; }
    const type = res.headers.get("Content-Type") || "";
    if (!type.startsWith("text/event-stream")) {
      let data = {};
      try { data = await res.json(); } catch (_) { /* not JSON */ }
      handleRejection(res.status, data, card, retry);
      return;
    }
    let finished = false;
    for await (const { event, data } of sseEvents(res)) {
      if (event === "start" && data.conversation_reset) {
        const assistant = thread.lastElementChild;
        const user = assistant.previousElementSibling;
        addDivider();
        thread.insertBefore(thread.lastElementChild, user);
      } else if (event === "step") {
        card.step(data);
      } else if (event === "answer") {
        card.answer(data);
        setTurns(data.turns_remaining);
        announce("Answer ready.");
        finished = true;
      } else if (event === "error") {
        card.error(data.message || "Something went wrong.", data.error === "llm_error" || data.error === "llm_timeout" ? retry : null);
        announce(data.message || "Something went wrong.");
        finished = true;
      }
    }
    if (!finished) card.error("The connection closed before the answer arrived.", retry);
  } catch (_) {
    card.error("Network error. Check your connection and try again.", retry);
  } finally {
    busy = false;
    updateControls();
    if (!locked) input.focus();
  }
}

function handleRejection(status, data, card, retry) {
  const msg = data.message || "Something went wrong.";
  // The question wasn't accepted, so remove it from the thread again.
  const assistant = thread.lastElementChild;
  const user = assistant && assistant.previousElementSibling;
  const removeAttempt = () => { assistant && assistant.remove(); user && user.classList.contains("msg-user") && user.remove(); syncEmptyState(); };
  switch (data.error) {
    case "rate_limited":
      removeAttempt();
      startCooldown(data.retry_after_seconds || 10, msg);
      break;
    case "turn_cap_reached":
      removeAttempt();
      lock();
      break;
    case "busy":
    case "empty_message":
    case "message_too_long":
      removeAttempt();
      showBanner(msg);
      break;
    default:
      card.error(msg, status >= 500 ? retry : null);
  }
}

// --- Wiring ---------------------------------------------------------------

function resizeInput() {
  const maxH = window.innerHeight * 0.4;
  input.style.height = "auto";
  input.style.height = `${Math.min(input.scrollHeight, maxH)}px`;
  input.classList.toggle("scrolls", input.scrollHeight > maxH);
  const left = maxChars - input.value.length;
  counter.textContent = left < 200 ? `${left} characters left` : "";
}

form.addEventListener("submit", (e) => {
  e.preventDefault();
  const q = input.value;
  if (!q.trim()) return;
  input.value = "";
  resizeInput();
  ask(q);
});

input.addEventListener("keydown", (e) => {
  if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
    e.preventDefault();
    form.requestSubmit();
  }
});
input.addEventListener("input", resizeInput);
window.addEventListener("resize", resizeInput);

$("logout").addEventListener("click", async () => {
  await fetch("/api/auth/logout", { method: "POST" });
  window.location.replace("/login");
});

$("new-chat").addEventListener("click", async () => {
  if (busy) return;
  const res = await fetch("/api/chat/new", { method: "POST" });
  if (res.status === 401) { window.location.replace("/login"); return; }
  const data = await res.json().catch(() => ({}));
  thread.replaceChildren();
  hideBanner();
  setTurns(data.turns_remaining);
  syncEmptyState();
  announce("Started a new conversation.");
  input.focus();
});

async function load() {
  const get = (url) => fetch(url).then((r) => {
    if (r.status === 401) { window.location.replace("/login"); throw new Error("signed out"); }
    return r.json();
  });
  try {
    const [me, starters, history] = await Promise.all([get("/api/me"), get("/api/starters"), get("/api/chat/history")]);
    setTurns(me.turns_remaining);
    const list = $("starters");
    (starters.starter_questions || []).forEach((q) => {
      const li = el("li");
      const b = el("button", "starter", q);
      b.type = "button";
      b.addEventListener("click", () => ask(q));
      li.append(b);
      list.append(li);
    });
    if (!list.children.length) $("starters-label").hidden = true;
    (history.exchanges || []).forEach(renderExchange);
    syncEmptyState();
    updateControls();
    if (thread.lastElementChild) thread.lastElementChild.scrollIntoView({ block: "end" });
  } catch (_) {
    syncEmptyState();
  } finally {
    $("loading").remove();
    document.getElementById("main").removeAttribute("aria-busy");
  }
}

resizeInput();
load();
