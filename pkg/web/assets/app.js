// guppi's shift view: the daemon's snapshot as a board, its log, the boxes, the 5h
// budget and the shift's totals, live from /v1/events (the control API's change
// stream: a whole snapshot, or one new event). Everything from the forge goes into
// the page as text, never as markup: titles are written by strangers.
"use strict";

// The board's columns and the status each takes, as pkg/shift has them.
const COLUMNS = ["Triage", "Backlog", "Implement", "Review", "QA", "Merge", "Done"];
const STATUS_COLUMN = { backlog: 1, implement: 2, review: 3, qa: 4, merge: 5, done: 6 };
const MAX_LOG = 500;

const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const $ = (id) => document.getElementById(id);

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined && text !== null) e.textContent = String(text);
  return e;
}

function column(it) {
  if (it.kind === "closed" || (!it.issue_open && it.status)) return 6;
  const st = (it.status || "").replace(/^status\//, "");
  return st in STATUS_COLUMN ? STATUS_COLUMN[st] : 0;
}

function badge(it) {
  if (it.waiting || it.kind === "operator") return ["operator", "waits on the operator"];
  if (it.kind === "stale" || it.kind === "error") return ["stuck", it.kind === "error" ? "error" : "stale"];
  if (it.kind === "working" || it.kind === "launched" || (it.box && it.claimed))
    return ["working", (it.persona || holder(it.ref) || "a box") + " working"];
  if (it.kind === "gate" || it.kind === "held") return ["held", "held: " + (it.detail || "budget")];
  if (it.kind === "ready") return ["held", "queued"];
  return null;
}

// holder is the persona of the working box tagged with the item, for an item a box
// holds without the claim (Khan's turns).
function holder(ref) {
  const b = ((snap && snap.boxes) || []).find((x) => x.item === ref && x.working);
  return b ? b.persona : "";
}

const pct = (f) => (f === undefined || f === null ? "?" : Math.round(f * 100) + "%");
const hhmm = (t) => {
  const d = new Date(t);
  return isNaN(d) || d.getFullYear() < 2000 ? "" :
    String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0");
};
function ago(t) {
  const d = new Date(t);
  if (isNaN(d) || d.getFullYear() < 2000) return "";
  const s = Math.max(0, Math.round((Date.now() - d) / 1000));
  return s < 90 ? s + "s" : s < 5400 ? Math.round(s / 60) + "m" : Math.round(s / 3600) + "h";
}

let snap = null;
let cfg = { writes: false, demo: false };

// ---- board -------------------------------------------------------------

function card(it, done) {
  const c = el("div", "card");
  c.dataset.ref = it.ref;
  const a = el("a");
  if (it.url && /^https?:\/\//.test(it.url)) { a.href = it.url; a.target = "_blank"; a.rel = "noopener noreferrer"; }
  a.append(el("div", "repo", it.repo), el("div", "num", "#" + it.number), el("div", "t", it.title));
  c.append(a);
  if (it.round > 0) c.append(el("div", "round", `send-back ${it.round} of ${it.max_rounds || "?"}`));
  if (done) {
    c.append(el("span", "badge done", it.detail && it.detail !== "closed" ? it.detail : "closed"));
    return c;
  }
  const b = badge(it);
  if (b) {
    c.append(el("span", "badge " + b[0], b[1]));
    if (b[0] === "operator") {
      c.classList.add("operator");
      c.title = it.waiting || "";
    }
  }
  return c;
}

function renderBoard() {
  const board = $("board");
  const before = new Map();
  if (!reduced) board.querySelectorAll(".card").forEach((c) => before.set(c.dataset.ref, c.getBoundingClientRect()));

  const cols = COLUMNS.map(() => []);
  for (const it of snap.items || []) cols[column(it)].push(it);
  for (const it of snap.done || []) if (!cols[6].some((x) => x.ref === it.ref)) cols[6].push(it);

  board.replaceChildren(...COLUMNS.map((name, i) => {
    const col = el("div", "col" + (i === 6 ? " done" : ""));
    const h = el("h3", null, name);
    if (cols[i].length) h.append(el("em", null, cols[i].length));
    col.append(h, ...cols[i].map((it) => card(it, i === 6)));
    return col;
  }));

  if (reduced) return;
  board.querySelectorAll(".card").forEach((c) => {
    const old = before.get(c.dataset.ref);
    if (!old) return;
    const now = c.getBoundingClientRect();
    const dx = old.left - now.left, dy = old.top - now.top;
    if (!dx && !dy) return;
    c.animate([{ transform: `translate(${dx}px, ${dy}px)` }, { transform: "none" }],
      { duration: 450, easing: "cubic-bezier(.2,.7,.2,1)" });
  });
}

// ---- log ---------------------------------------------------------------

function lineClass(e) {
  const t = e.text || "";
  const rest = e.ref && t.startsWith(e.ref + ":") ? t.slice(e.ref.length + 1) : t;
  if (/merged PR #/.test(t) && !/would merge/.test(t)) return "merge";
  if (/not merged|: error:|: stale:|failed/.test(t)) return "bad";
  if (/\*\*[A-Z][^*]*\*\*|Review: |Verification: |Reproduction: /.test(t)) return "verdict";
  if (e.kind === "moved") return "move";
  if (e.kind === "launched") return "launch";
  if (e.kind === "operator" || e.kind === "gate" || e.kind === "held" || /^watch: holding/.test(t) || /not launching|send-back/.test(t)) return "warn";
  if (/^ {2,}/.test(rest)) return "sub";
  return e.ref ? "item" : "";
}

function logLine(e) {
  const d = el("div", "ln " + lineClass(e));
  d.append(el("span", "at", hhmm(e.at)), document.createTextNode(e.text || ""));
  return d;
}

function renderLog() {
  const log = $("log");
  log.replaceChildren(...(snap.events || []).slice(-MAX_LOG).map(logLine));
  log.scrollTop = log.scrollHeight;
}

function appendLog(e) {
  const log = $("log");
  const atEnd = log.scrollHeight - log.scrollTop - log.clientHeight < 40;
  log.append(logLine(e));
  while (log.childElementCount > MAX_LOG) log.firstElementChild.remove();
  if (atEnd) log.scrollTop = log.scrollHeight;
}

// ---- bottom strip ------------------------------------------------------

function renderBoxes() {
  const b = snap.budget || {};
  const boxes = (snap.boxes || []).filter((x) => x.working || x.usage_paused);
  const n = Math.max(b.cap || 0, boxes.length);
  const slots = [];
  for (let i = 0; i < n; i++) {
    const x = boxes[i];
    if (!x) { slots.push(el("div", "slot", "free")); continue; }
    const s = el("div", "slot busy" + (x.usage_paused ? " paused" : ""));
    s.append(el("span", null, `${x.persona || "?"}${x.stage ? " · " + x.stage : ""}`),
      el("span", "dim", (x.item || x.id).replace(/^[^/]+\//, "")));
    s.title = x.id + (x.usage_paused ? " (paused by the usage watch)" : "");
    slots.push(s);
  }
  $("boxes").replaceChildren(...slots);
}

function renderBudget() {
  const b = snap.budget || {};
  const h5 = b.five_hour;
  $("h5").textContent = pct(h5);
  let gate = (b.gate && b.gate.length) ? "holding: " + b.gate[0] : "launching";
  if (b.pause && b.pause.length) gate = "pausing boxes: " + b.pause[0];
  if (!b.known || b.stale) gate += " (stale reading)";
  $("gate").textContent = gate;
  $("fill").style.width = Math.min(100, Math.max(0, (h5 || 0) * 100)) + "%";
  for (const [id, v, label] of [["mark-launch", b.launch_max_5h, "launch"], ["mark-pause", b.pause_max_5h, "pause"]]) {
    const m = $(id);
    m.hidden = !v;
    if (v) { m.style.left = v * 100 + "%"; m.firstElementChild.textContent = `${label} ${pct(v)}`; }
  }
  $("reset").textContent = b.five_hour_resets && hhmm(b.five_hour_resets)
    ? "resets " + hhmm(b.five_hour_resets) + (b.window ? " · window " + b.window : "") : (b.window ? "window " + b.window : "");
}

function renderShift() {
  const s = snap.shift || {};
  $("c-merged").textContent = s.merged || 0;
  $("c-boxes").textContent = s.launched || 0;
  $("c-boxes").nextElementSibling.textContent = `boxes launched, ${s.archived || 0} thrown away`;
  $("c-moves").textContent = s.moves || 0;
  $("c-caught").textContent = s.caught || 0;
  $("c-operator").textContent = s.operator || 0;
  $("c-handed").textContent = (s.handed || []).length;
  $("since").textContent = s.start && hhmm(s.start) ? "since " + hhmm(s.start) : "";
}

function renderHeader() {
  $("portfolio").textContent = snap.portfolio || "";
  $("term-title").textContent = "guppi watch --portfolio " + (snap.portfolio || "");
  const mode = (snap.policy && snap.policy.mode) || "?";
  $("mode").textContent = mode;
  $("mode").className = "mode " + mode;
  const paused = !!(snap.policy && snap.policy.paused);
  $("paused").hidden = !paused;
  $("pause").hidden = !cfg.writes || paused;
  $("resume").hidden = !cfg.writes || !paused;
  $("version").textContent = snap.version || "";
  renderBlocked();
  const err = $("error");
  if (!connError) {
    err.hidden = !snap.error;
    err.textContent = snap.error ? "last pass failed: " + snap.error : "";
  }
  document.title = `guppi ${snap.portfolio || ""}` + ((snap.items || []).some((i) => i.waiting) ? " ◆" : "");
}

// usageReason is a gate or pause reason that comes from the Claude subscription's
// usage, not from the box limit: those are what the header calls out.
function usageReason(r) {
  return /window|subscription|usage reading|rejecting/.test(r);
}

// renderBlocked is the loud line under the header while usage keeps boxes from
// starting (or interrupts them): what, why, when it lifts, and what waits on it.
function renderBlocked() {
  const b = snap.budget || {};
  const pausing = (b.pause || []).filter(usageReason);
  const gate = (b.gate || []).filter(usageReason);
  const on = pausing.length > 0 || gate.length > 0;
  $("blocked").hidden = !on;
  $("usage-pill").hidden = !on;
  if (!on) return;
  const held = (snap.items || []).filter((i) => (i.kind === "gate" || i.kind === "held" || i.kind === "ready") && !i.box);
  $("blocked").className = "blocked" + (pausing.length ? " pausing" : "");
  $("blocked-what").textContent = pausing.length ? "USAGE LIMIT: PAUSING BOXES" : "USAGE LIMIT: NO NEW BOXES";
  const why = (pausing.length ? pausing : gate).join("; ");
  const resets = b.five_hour_resets && hhmm(b.five_hour_resets) ? " · lifts by " + hhmm(b.five_hour_resets) : "";
  const waiting = held.length ? ` · ${held.length} item${held.length === 1 ? "" : "s"} held (${held.map((i) => "#" + i.number).join(", ")})` : "";
  $("blocked-why").textContent = why + resets + waiting;
}

function renderPass() {
  $("pass").textContent = snap && snap.pass_at && ago(snap.pass_at) ? "pass " + ago(snap.pass_at) + " ago" : "";
}

function render() {
  renderHeader();
  renderBoard();
  renderBoxes();
  renderBudget();
  renderShift();
  renderPass();
}

// ---- live --------------------------------------------------------------

function setConn(ok, text) {
  const c = $("conn");
  c.className = "conn " + (ok ? "live" : "down");
  c.textContent = text;
}

// The reason the stream failed: the proxy says why in /v1/state's error. A browser
// gives an EventSource up for good on an HTTP error (the daemon not answering is a
// 502), so connect starts a new one itself, backing off to 10s.
let retryMs = 1000;
let connError = "";

async function explain() {
  try {
    const r = await fetch("v1/state");
    if (r.ok) return "";
    const b = await r.json().catch(() => ({}));
    return b.error || "HTTP " + r.status;
  } catch (e) {
    return "guppi web isn't answering: " + e.message;
  }
}

function showConnError(msg) {
  connError = msg;
  const err = $("error");
  if (msg) {
    err.hidden = false;
    err.textContent = msg;
  } else if (!(snap && snap.error)) {
    err.hidden = true;
  }
}

function connect() {
  const es = new EventSource("v1/events");
  es.onopen = () => {
    retryMs = 1000;
    setConn(true, "● live");
    showConnError("");
  };
  es.onerror = async () => {
    setConn(false, "● disconnected, retrying");
    if (es.readyState !== EventSource.CLOSED) return; // the browser retries this one
    es.close();
    showConnError(await explain());
    setTimeout(connect, retryMs);
    retryMs = Math.min(retryMs * 2, 10000);
  };
  es.onmessage = (m) => {
    let c;
    try { c = JSON.parse(m.data); } catch { return; }
    if (c.snapshot) {
      const fresh = !snap || (snap.events || []).length > (c.snapshot.events || []).length ||
        (snap.shift && c.snapshot.shift && snap.shift.start !== c.snapshot.shift.start);
      snap = c.snapshot;
      render();
      if (fresh || $("log").childElementCount === 0) renderLog();
    } else if (c.event && snap) {
      snap.events = (snap.events || []).concat([c.event]).slice(-MAX_LOG);
      appendLog(c.event);
    }
  };
}

async function setPaused(paused) {
  const word = paused ? "pause" : "resume";
  const what = paused ? "Pause the policy? Nothing new launches until you resume." : "Resume the policy?";
  if (!window.confirm(what)) return;
  try {
    const r = await fetch("v1/" + word, { method: "POST", headers: { "X-Guppi-Write": "1" } });
    if (!r.ok) throw new Error((await r.text()) || "HTTP " + r.status);
    snap = await r.json();
    render();
  } catch (e) {
    const err = $("error");
    err.hidden = false;
    err.textContent = `could not ${word}: ${e.message}`;
  }
}

async function main() {
  try { cfg = await (await fetch("config.json")).json(); } catch { /* read-only */ }
  $("demo").hidden = !cfg.demo;
  $("pause").onclick = () => setPaused(true);
  $("resume").onclick = () => setPaused(false);
  connect();
  setInterval(renderPass, 1000);
}

main();
