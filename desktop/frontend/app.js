"use strict";
const $ = id => document.getElementById(id);
const api = new Proxy({}, { get: (_, f) => (...a) => window.go.main.App[f](...a) });
const still = matchMedia("(prefers-reduced-motion: reduce)");
let peers = [], state = {}, jobs = new Map(), staged = [], target = null, pair = { stage: "off", found: [] };

const icons = {
  mac: '<path d="M5 6h14v10H5zM2.5 19h19"/>', windows: '<path d="M3 5h18v11H3zM9 20h6M12 16v4"/>',
  android: '<rect x="7" y="2.5" width="10" height="19" rx="2"/><path d="M11 18.5h2"/>', linux: '<path d="M3 5h18v11H3zM9 20h6M12 16v4"/>',
  other: '<circle cx="12" cy="12" r="8"/>'
};
const size = n => { let u = ["B", "kB", "MB", "GB", "TB"], i = 0; while (n >= 1000 && i < 4) { n /= 1000; i++; } return (i && n < 10 ? n.toFixed(1) : Math.round(n)) + " " + u[i]; };
const files = n => n === 1 ? "1 file" : n + " files";
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
const over = t => ["done", "stopped", "failed"].includes(t.state);
const svg = os => '<svg viewBox="0 0 24 24">' + (icons[os] || icons.other) + "</svg>";

let noticeBase = "", noticeTimer;
function notice(s, brief) {
  if (!brief) noticeBase = s;
  $("notice").textContent = s; $("notice").hidden = !s;
  clearTimeout(noticeTimer);
  if (brief) noticeTimer = setTimeout(() => notice(noticeBase), 7000);
}
const trouble = e => notice(String(e && e.message || e).replace(/^./, c => c.toUpperCase()), true);

/* The well: rings and spokes of the classic wormhole diagram. */
const TAU = Math.PI * 2;
function shape() {
  const w = $("space").clientWidth, h = $("space").clientHeight, few = h < 320;
  const rx = Math.min(w * 0.36, 250), ry = Math.min(h * 0.29, rx * 0.72);
  return { w, h, cx: w / 2, cy: h * (few ? 0.42 : 0.41), rx, ry, deep: Math.min(h * 0.2, 120) };
}
const at = (s, k, a) => ({ x: s.cx + s.rx * k * Math.cos(a), y: s.cy + s.ry * k * Math.sin(a) + s.deep * Math.pow(1 - k, 2.6) });
const angle = (i, n) => (n === 1 ? -Math.PI / 2 : n === 2 ? Math.PI + i * Math.PI : -Math.PI / 2 + i * TAU / n);

function draw(now) {
  const c = $("well"), s = shape(), r = devicePixelRatio || 1;
  if (c.width !== Math.round(s.w * r) || c.height !== Math.round(s.h * r)) { c.width = Math.round(s.w * r); c.height = Math.round(s.h * r); place(); }
  const g = c.getContext("2d");
  g.setTransform(r, 0, 0, r, 0, 0); g.clearRect(0, 0, s.w, s.h);
  if (peers.length > 6 || !peers.length) return;
  const css = getComputedStyle(document.documentElement), ink = css.getPropertyValue("--well"), pull = css.getPropertyValue("--pull");
  g.lineWidth = 1;
  for (let j = 0; j < 11; j++) {
    const k = 0.1 + 0.9 * Math.pow(j / 10, 1.35);
    g.strokeStyle = `rgba(${ink},${j === 10 ? .55 : .3})`;
    g.beginPath();
    for (let i = 0; i <= 72; i++) { const p = at(s, k, i / 72 * TAU); i ? g.lineTo(p.x, p.y) : g.moveTo(p.x, p.y); }
    g.stroke();
  }
  g.strokeStyle = `rgba(${ink},.2)`;
  for (let i = 0; i < 24; i++) {
    g.beginPath();
    for (let j = 0; j <= 20; j++) { const p = at(s, 1 - .9 * j / 20, i / 24 * TAU); j ? g.lineTo(p.x, p.y) : g.moveTo(p.x, p.y); }
    g.stroke();
  }
  const t = still.matches ? .5 : now / 1400;
  for (const job of jobs.values()) {
    if (job.state !== "active" && job.state !== "paused") continue;
    const i = peers.findIndex(p => p.id === job.peerID);
    if (i < 0) continue;
    const a = angle(i, peers.length);
    g.strokeStyle = g.fillStyle = pull; g.lineWidth = 2;
    g.beginPath();
    for (let j = 0; j <= 24; j++) { const p = at(s, 1 - .9 * j / 24, a); j ? g.lineTo(p.x, p.y) : g.moveTo(p.x, p.y); }
    g.stroke();
    if (job.state !== "active") continue;
    for (let d = 0; d < 4; d++) {
      let f = (t + d / 4) % 1; if (job.dir === "in") f = 1 - f;
      const p = at(s, .1 + .9 * f, a);
      g.beginPath(); g.arc(p.x, p.y, 2 + 4 * f, 0, TAU); g.fill();
    }
  }
}
let looping = false;
function tick(now) {
  draw(now || 0);
  looping = !still.matches && [...jobs.values()].some(j => j.state === "active");
  if (looping) requestAnimationFrame(tick);
}
const redraw = () => { if (!looping) requestAnimationFrame(tick); };
addEventListener("resize", redraw);
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", redraw);

function place() {
  const s = shape(), many = peers.length > 6;
  $("ring").classList.toggle("many", many);
  [...$("ring").children].forEach((b, i) => {
    if (many) { b.style.left = b.style.top = ""; return; }
    const p = at(s, 1, angle(i, peers.length));
    b.style.left = Math.max(60, Math.min(s.w - 60, p.x)) + "px"; b.style.top = Math.max(38, p.y) + "px";
  });
}

function showPeers() {
  const held = document.activeElement && document.activeElement.dataset ? document.activeElement.dataset.id : null;
  $("ring").replaceChildren(...peers.map(p => {
    const b = el("button", "dev" + (p.online ? "" : " off")), i = el("i"), n = el("span", "", p.name);
    i.innerHTML = svg(p.os);
    n.dir = "auto"; b.dataset.id = p.id; b.setAttribute("aria-label", p.online ? "Send to " + p.name : p.name + ", not on this Wi-Fi");
    b.append(i, n); b.onclick = () => choose(p);
    return b;
  }));
  if (held) { const b = [...$("ring").children].find(x => x.dataset.id === held); if (b) b.focus(); }
  $("first").hidden = peers.length > 0; $("add").hidden = !peers.length;
  place(); progressRings(); showHint(); redraw();
}
function progressRings() {
  for (const b of $("ring").children) {
    const j = [...jobs.values()].find(j => j.peerID === b.dataset.id && j.state === "active");
    b.firstChild.style.setProperty("--p", j ? (j.total ? j.done / j.total * 100 : 100) + "%" : "0%");
  }
}
function showHint() {
  const on = peers.filter(p => p.online).length;
  $("hint").hidden = !peers.length || peers.length > 6;
  $("hint").textContent = !on ? "Your devices aren't on this Wi-Fi right now. Open Wifihole on them."
    : staged.length ? "Click the device to send to." : "Click a device, or drop files on it.";
  $("seen").textContent = !peers.length ? "Not paired yet" : on === 1 ? "1 device ready" : on + " devices ready";
}
function showMe() { $("name").textContent = state.name || "Wifihole"; showHint(); }

async function send(id, paths) { if (!paths || !paths.length) return; try { await api.Send(id, paths); clearStaged(); } catch (e) { trouble(e); } }
function clearStaged() { api.ClearStaged(); setStaged([]); }
function setStaged(p) {
  staged = p; $("staged").hidden = !p.length;
  $("staged").firstChild.textContent = p.length === 1 ? p[0].split(/[\\/]/).pop() + " is ready to send" : p.length + " items are ready to send";
  showHint();
}
$("unstage").onclick = clearStaged;
function choose(p) {
  if (!p.online) return trouble(p.name + " isn't on this Wi-Fi right now. Open Wifihole there first.");
  if (staged.length) return send(p.id, staged);
  target = p; $("pickWho").textContent = "Send to " + p.name; $("pick").showModal();
}
$("pickFiles").onclick = async () => { $("pick").close(); try { send(target.id, await api.PickFiles()); } catch (e) { trouble(e); } };
$("pickFolder").onclick = async () => { $("pick").close(); try { const d = await api.PickFolder(); if (d) send(target.id, [d]); } catch (e) { trouble(e); } };
for (const b of document.querySelectorAll(".close")) b.onclick = () => b.closest("dialog").close();

/* transfers */
function speed(j) {
  const now = performance.now();
  if (!j.mark) { j.mark = { t: now, d: j.done }; return ""; }
  const dt = (now - j.mark.t) / 1000;
  if (dt > 1) { const v = (j.done - j.mark.d) / dt; j.rate = j.rate ? j.rate * .6 + v * .4 : v; j.mark = { t: now, d: j.done }; }
  return j.rate > 0 ? ", " + size(j.rate) + "/s" : "";
}
function row(j) {
  let r = document.getElementById("j" + j.id);
  if (!r) { r = el("div", "job"); r.id = "j" + j.id; $("log").prepend(r); while ($("log").children.length > 30) { const x = $("log").lastChild; jobs.delete(x.id.slice(1)); x.remove(); } }
  r.className = "job " + (["done", "failed", "paused"].includes(j.state) ? j.state : "");
  const title = el("b", "", j.title), p = el("p"); title.dir = "auto";
  const who = (j.dir === "in" ? "From " : "To ") + "\u2068" + j.peer + "\u2069";
  const out = [title, p];
  const bar = () => { const g = el("progress"); g.max = j.total || 1; g.value = j.done; out.push(g); };
  if (j.state === "connecting") p.textContent = who + ". Connecting…";
  else if (j.state === "active") { p.textContent = who + ". " + size(j.done) + " of " + size(j.total) + speed(j); bar(); }
  else if (j.state === "paused") { p.textContent = "Paused at " + size(j.done) + ". It continues when \u2068" + j.peer + "\u2069 is back on the Wi-Fi."; bar(); }
  else if (j.state === "done") p.append(el("em", "", j.dir === "in" ? "Received" : "Sent"), " " + (j.dir === "in" ? "from " : "to ") + "\u2068" + j.peer + "\u2069. " + size(j.total));
  else p.textContent = j.error.includes(j.peer) ? j.error : who + ". " + j.error;
  let b = r.querySelector("button");
  const act = !over(j) ? "Cancel" : j.state === "done" ? (j.dir === "in" ? "Show" : "") : j.dir === "out" ? "Retry" : "";
  if (act && (!b || b.textContent !== act)) {
    b = el("button", "", act);
    b.onclick = async () => { try { await api[act](j.id); } catch (e) { trouble(e); } };
  }
  // keep the same button node while progress ticks, so a click on Cancel always lands
  for (const c of [...r.children]) if (c !== b || !act) c.remove();
  if (act && !b.isConnected) r.append(b);
  if (act) b.before(...out); else r.append(...out);
}
function onTransfer(t) {
  const old = jobs.get(t.id);
  if (old && old.seq >= t.seq) return;
  if (old && old.state === "active") { t.mark = old.mark; t.rate = old.rate; }
  jobs.set(t.id, t); row(t); progressRings(); redraw(); showClear();
}

const showClear = () => $("clear").hidden = ![...jobs.values()].some(over);
$("clear").onclick = () => {
  api.ClearList();
  for (const j of [...jobs.values()]) if (over(j)) { jobs.delete(j.id); const r = document.getElementById("j" + j.id); if (r) r.remove(); }
  showClear();
};

/* pairing */
function showPair(p) {
  const was = pair.stage; pair = p;
  if (p.stage === "off") { if ($("pairing").open) $("pairing").close(); return; }
  const text = { looking: ["Pair a device", p.found.length ? "Choose your other device. Its name shows once you're connected." : "On your other device, open Wifihole and choose Pair a device too. It will show up here."],
    code: ["Is this the number on \u2068" + p.peer + "\u2069 too?", "If both screens show the same number, they are talking straight to each other."],
    waiting: ["Now confirm on \u2068" + p.peer + "\u2069", "Choose Yes, pair there as well."],
    done: ["Paired with \u2068" + p.peer + "\u2069", "That's it. From now on, files between them arrive without asking."],
    error: ["Not paired", p.error] }[p.stage];
  $("pairTitle").textContent = text[0]; $("pairText").textContent = text[1];
  $("pairCode").hidden = p.stage !== "code" && p.stage !== "waiting";
  $("pairCode").textContent = p.code.slice(0, 3) + " " + p.code.slice(3);
  $("pairFound").replaceChildren(...(p.stage === "looking" ? p.found : []).map(d => {
    const li = el("li"), b = el("button"), n = el("span", "", d.name); n.dir = "auto"; b.innerHTML = svg(d.os); b.append(n);
    b.onclick = () => { b.disabled = true; api.PairPick(d.id); }; li.append(b); return li;
  }));
  if (was !== p.stage || !$("pairRow").children.length) {
    const btn = (t, f, c) => { const b = el("button", c || "", t); b.onclick = f; return b; };
    const stop = () => { api.PairStop(); $("pairing").close(); };
    $("pairRow").replaceChildren(...{ looking: [btn("Cancel", stop)], waiting: [btn("Cancel", stop)],
      code: [btn("No", () => api.PairConfirm(false)), btn("Yes, pair", () => api.PairConfirm(true), "main")],
      done: [btn("Pair another", () => api.PairStart()), btn("Done", () => $("pairing").close(), "main")],
      error: [btn("Close", stop), btn("Try again", () => api.PairStart(), "main")] }[p.stage]);
  }
  if (!$("pairing").open) { for (const d of document.querySelectorAll("dialog[open]")) d.close(); $("pairing").showModal(); $("pairTitle").focus(); }
}
$("add").onclick = $("firstPair").onclick = () => api.PairStart();
$("pairing").addEventListener("cancel", () => { if (pair.stage !== "done") api.PairStop(); });

/* settings */
let sureDo = null;
function sure(title, text, yes, f) { $("sureTitle").textContent = title; $("sureText").textContent = text; $("sureYes").textContent = yes; sureDo = f; $("sure").showModal(); }
$("sureYes").onclick = async () => { $("sure").close(); await tryPref(sureDo); };
async function tryPref(f) {
  $("prefError").hidden = true;
  try { await f(); } catch (x) { $("prefError").textContent = String(x && x.message || x).replace(/^./, c => c.toUpperCase()); $("prefError").hidden = false; }
  await reload(); fillPrefs();
}
function fillPrefs() {
  $("prefName").value = state.name; $("prefFolder").textContent = state.folder; $("prefLogin").checked = state.login; $("prefMenu").checked = state.menu;
  $("menuBox").hidden = state.platform !== "windows"; $("menuMac").hidden = state.platform !== "darwin";
  $("mineBox").hidden = !peers.length;
  $("mine").replaceChildren(...peers.map(p => {
    const li = el("li"), s = el("span", "", p.name), b = el("button", "", "Remove"); s.dir = "auto"; s.append(el("small", "", p.online ? "Here" : "Away"));
    b.onclick = () => sure("Remove " + p.name + "?", "It can no longer send to or receive from any of your devices.", "Remove", () => api.Remove(p.id));
    li.append(s, b); return li;
  }), (() => { const li = el("li"), b = el("button", "quiet", "Forget all devices"); b.onclick = () => sure("Forget all devices?", "This computer leaves your other devices and must be paired again.", "Forget all", () => api.ForgetAll()); li.append(b); return li; })());
}
async function reload() { const s = await api.State(); state = s; peers = s.devices || []; showMe(); showPeers(); }
$("settings").onclick = async () => { $("prefError").hidden = true; await reload(); fillPrefs(); $("prefs").showModal(); };
$("prefName").onchange = e => tryPref(() => api.SetName(e.target.value));
$("prefLogin").onchange = e => tryPref(() => api.SetLogin(e.target.checked));
$("prefMenu").onchange = e => tryPref(() => api.SetMenu(e.target.checked));
$("prefChange").onclick = () => tryPref(() => api.ChangeFolder());

addEventListener("contextmenu", e => { if (!e.target.closest("input")) e.preventDefault(); });
(async function () {
  const rt = window.runtime;
  rt.EventsOn("devices", p => { peers = p || []; showPeers(); if ($("prefs").open && !$("prefs").contains(document.activeElement)) fillPrefs(); });
  rt.EventsOn("pair", showPair);
  rt.EventsOn("staged", setStaged);
  rt.EventsOn("transfer", onTransfer);
  rt.EventsOn("notice", s => notice(s));
  rt.OnFileDrop((x, y, paths) => {
    if (!paths || !paths.length || document.querySelector("dialog[open]")) return;
    const hit = document.elementFromPoint(x, y), dev = hit && hit.closest(".dev");
    dev ? send(dev.dataset.id, paths) : setStaged(paths);
  }, false);
  await reload();
  if (state.notice) notice(state.notice);
  if (state.staged && state.staged.length) setStaged(state.staged);
  (state.jobs || []).forEach(onTransfer);
})();
