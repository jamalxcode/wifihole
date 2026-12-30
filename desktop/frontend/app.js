"use strict";
const $ = id => document.getElementById(id);
const api = new Proxy({}, { get: (_, f) => (...a) => window.go.main.App[f](...a) });
const still = matchMedia("(prefers-reduced-motion: reduce)");
let peers = [], settings = {}, jobs = new Map(), staged = [], asking = null, target = null;

const icons = {
  mac: '<path d="M5 6h14v10H5zM2.5 19h19"/>', windows: '<path d="M3 5h18v11H3zM9 20h6M12 16v4"/>',
  android: '<rect x="7" y="2.5" width="10" height="19" rx="2"/><path d="M11 18.5h2"/>', linux: '<path d="M3 5h18v11H3zM9 20h6M12 16v4"/>',
  other: '<circle cx="12" cy="12" r="8"/>'
};
const size = n => { let u = ["B", "kB", "MB", "GB", "TB"], i = 0; while (n >= 1000 && i < 4) { n /= 1000; i++; } return (i && n < 10 ? n.toFixed(1) : Math.round(n)) + " " + u[i]; };
const files = n => n === 1 ? "1 file" : n + " files";
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
const over = t => ["done", "declined", "stopped", "failed"].includes(t.state);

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
  if (peers.length > 6) return;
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
    if (over(job) || job.state === "connecting") continue;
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
    const b = el("button", "dev"), i = el("i"), n = el("span", "", p.name);
    i.innerHTML = '<svg viewBox="0 0 24 24">' + (icons[p.os] || icons.other) + "</svg>";
    n.dir = "auto"; b.dataset.id = p.id; b.title = p.name; b.setAttribute("aria-label", "Send to " + p.name);
    b.append(i, n); b.onclick = () => choose(p);
    return b;
  }));
  if (held) { const b = [...$("ring").children].find(x => x.dataset.id === held); if (b) b.focus(); }
  place(); progressRings(); showHint(); redraw();
}
function progressRings() {
  for (const b of $("ring").children) {
    const j = [...jobs.values()].find(j => j.peerID === b.dataset.id && j.state === "active");
    b.firstChild.style.setProperty("--p", j ? (j.total ? j.done / j.total * 100 : 100) + "%" : "0%");
  }
}
function showHint() {
  $("hint").hidden = peers.length > 6;
  $("hint").textContent = settings.visible === false ? "You're hidden. Turn on Visible in Settings to find and receive."
    : !peers.length ? "Looking for devices. Open Wifihole on another one, on this same Wi-Fi."
    : staged.length ? "Click the device to send to." : "Click a device, or drop files on it.";
}
function showMe() {
  $("name").textContent = settings.name || "Wifihole";
  $("seen").textContent = settings.visible === false ? "Hidden" : "Visible on this Wi-Fi";
  showHint();
}

async function send(id, paths) { if (!paths || !paths.length) return; try { await api.Send(id, paths); setStaged([]); } catch (e) { trouble(e); } }
function setStaged(p) {
  staged = p; $("staged").hidden = !p.length;
  $("staged").firstChild.textContent = p.length === 1 ? p[0].split(/[\\/]/).pop() + " is ready to send" : p.length + " items are ready to send";
  showHint();
}
$("unstage").onclick = () => setStaged([]);
function choose(p) {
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
  r.className = "job " + (j.state === "done" ? "done" : j.state === "failed" ? "failed" : "");
  const title = el("b", "", j.title), p = el("p"); title.dir = "auto";
  const who = (j.dir === "in" ? "From " : "To ") + "\u2068" + j.peer + "\u2069";
  const out = [title, p];
  if (j.state === "connecting") p.textContent = who + ". Connecting…";
  else if (j.state === "waiting" && j.dir === "out") p.append("Waiting for \u2068" + j.peer + "\u2069 to accept. Number: ", el("strong", "", j.code));
  else if (j.state === "waiting") p.textContent = who + ". Waiting for your answer";
  else if (j.state === "active") { p.textContent = who + ". " + size(j.done) + " of " + size(j.total) + speed(j); const g = el("progress"); g.max = j.total || 1; g.value = j.done; out.push(g); }
  else if (j.state === "done") p.append(el("em", "", j.dir === "in" ? "Received" : "Sent"), " " + (j.dir === "in" ? "from " : "to ") + "\u2068" + j.peer + "\u2069. " + size(j.total));
  else p.textContent = who + ". " + j.error;
  let b = r.querySelector("button");
  const act = !over(j) && !(j.dir === "in" && j.state === "waiting") ? "Cancel" : j.state === "done" && j.dir === "in" ? "Show" : "";
  if (act && (!b || b.textContent !== act)) { b = el("button", "", act); b.onclick = () => act === "Cancel" ? api.Cancel(j.id) : api.Show(j.id); }
  // keep the same button node while progress ticks, so a click on Cancel always lands
  for (const c of [...r.children]) if (c !== b || !act) c.remove();
  if (act && !b.isConnected) r.append(b);
  if (act) b.before(...out); else r.append(...out);
}
function onTransfer(t) {
  const old = jobs.get(t.id);
  if (old && over(old)) return;
  if (old) { t.mark = old.mark; t.rate = old.rate; }
  jobs.set(t.id, t); row(t); progressRings(); redraw();
  if (asking === t.id && t.state !== "waiting") { asking = null; $("ask").close(); }
  nextAsk();
}
function nextAsk() {
  if (asking) return;
  const t = [...jobs.values()].find(j => j.dir === "in" && j.state === "waiting" && !j.answered);
  if (!t) return;
  for (const d of document.querySelectorAll("dialog[open]")) d.close();
  asking = t.id;
  $("askWho").textContent = t.peer + " wants to send you " + (t.count === 1 ? "a file" : files(t.count));
  $("askWhat").textContent = size(t.total) + " in total";
  $("askList").replaceChildren(...t.names.slice(0, 20).map(n => { const li = el("li", "", n); li.dir = "auto"; return li; }), ...(t.count > 20 ? [el("li", "", "and " + (t.count - 20) + " more")] : []));
  $("askCode").textContent = t.code; $("askAlways").checked = false;
  $("ask").showModal(); $("askWho").focus();
}
function reply(yes) {
  const id = asking; if (!id) return;
  const always = $("askAlways").checked;
  jobs.get(id).answered = true; asking = null; $("ask").close();
  Promise.resolve(api.Answer(id, yes, yes && always)).then(async () => { if (always) settings = (await api.State()).settings; });
  nextAsk();
}
$("yes").onclick = () => reply(true); $("no").onclick = () => reply(false);
$("ask").addEventListener("cancel", e => { e.preventDefault(); reply(false); });

/* settings */
function fillPrefs() {
  $("prefName").value = settings.name; $("prefVisible").checked = settings.visible; $("prefFolder").textContent = settings.folder;
  const t = Object.entries(settings.trusted || {}); $("trustBox").hidden = !t.length;
  $("trust").replaceChildren(...t.map(([id, n]) => { const li = el("li"), s = el("span", "", n), b = el("button", "", "Ask again"); s.dir = "auto"; b.onclick = async () => { await api.Untrust(id); await reload(); fillPrefs(); }; li.append(s, b); return li; }));
}
async function reload() { settings = (await api.State()).settings; showMe(); }
$("settings").onclick = async () => { await reload(); fillPrefs(); $("prefs").showModal(); };
$("prefName").onchange = async e => { try { await api.SetName(e.target.value); } catch (x) { trouble(x); } await reload(); e.target.value = settings.name; };
$("prefVisible").onchange = async e => { try { await api.SetVisible(e.target.checked); } catch (x) { trouble(x); } reload(); };
$("prefChange").onclick = async () => { try { await api.ChangeFolder(); } catch (x) { trouble(x); } await reload(); fillPrefs(); };
$("again").onclick = () => { api.Refresh(); $("again").textContent = "Searching…"; setTimeout(() => $("again").textContent = "Search again", 2500); };

addEventListener("contextmenu", e => { if (!e.target.closest("input")) e.preventDefault(); });
(async function () {
  const rt = window.runtime;
  rt.EventsOn("peers", p => { peers = p || []; showPeers(); });
  rt.EventsOn("transfer", onTransfer);
  rt.EventsOn("notice", s => notice(s));
  rt.OnFileDrop((x, y, paths) => {
    if (!paths || !paths.length || document.querySelector("dialog[open]")) return;
    const hit = document.elementFromPoint(x, y), dev = hit && hit.closest(".dev");
    dev ? send(dev.dataset.id, paths) : setStaged(paths);
  }, false);
  const s = await api.State();
  settings = s.settings; peers = s.peers || [];
  if (s.notice) notice(s.notice);
  showMe(); showPeers();
  (s.pending || []).forEach(onTransfer);
})();
