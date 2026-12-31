"use strict";
const $ = id => document.getElementById(id);
const api = new Proxy({}, { get: (_, f) => (...a) => window.go.main.App[f](...a) });
const still = matchMedia("(prefers-reduced-motion: reduce)");
let peers = [], everyone = [], state = {}, jobs = new Map(), staged = [], pair = { stage: "off", found: [] };

/* Words. English is the key; ar.json holds the Arabic, for the engine's messages too. */
let words = {}, patterns = [];
const fill = (s, a) => s.replace(/\{(\d)\}/g, (_, i) => a[i]);
const T = (s, ...a) => fill(state.lang === "ar" && words[s] || s, a);
const iso = s => "\u2068" + s + "\u2069"; // keeps an Arabic name in place inside English, and the reverse
function E(s) {
  s = String(s && s.message || s).replace(/^./, c => c.toUpperCase());
  if (state.lang !== "ar") return s;
  const t = s.replace(/\.$/, "");
  if (words[t]) return words[t] + ".";
  if (words[t + "."]) return words[t + "."];
  for (const [re, ar] of patterns) { const m = t.match(re); if (m) return fill(ar, m.slice(1).map(iso)) + "."; }
  return s;
}
async function loadWords() {
  try { words = await (await fetch("words/ar.json")).json(); } catch (e) { words = {}; }
  patterns = Object.keys(words).filter(k => /\{\d\}/.test(k) && k.replace(/\{\d\}/g, "").length > 11).sort((a, b) => b.length - a.length)
    .map(k => [new RegExp("^" + k.replace(/\.$/, "").replace(/[.*+?^$()|[\]\\]/g, "\\$&").replace(/\{\d\}/g, "(.+)") + "$"), words[k].replace(/\.$/, "")]);
}
function speak() {
  document.documentElement.lang = state.lang; document.documentElement.dir = state.lang === "ar" ? "rtl" : "ltr";
  for (const e of document.querySelectorAll("[data-t]")) { e.dataset.t = e.dataset.t || e.textContent; e.textContent = T(e.dataset.t); }
  $("log").setAttribute("aria-label", T("Transfers"));
}

const icons = {
  laptop: '<path d="M5 5.5h14v10H5zM2 18.5h20"/>',
  desktop: '<path d="M3 4.5h18v11.5H3zM12 16v3.5M8 19.5h8"/>',
  tower: '<rect x="1.8" y="5.5" width="13.7" height="9.7"/><path d="M8.6 15.2v3.6M5.6 18.8h6"/><rect x="17.7" y="4" width="4.7" height="14.8" rx="1"/><path d="M19.6 7h.9"/>',
  phone: '<rect x="7" y="2.5" width="10" height="19" rx="2"/><path d="M11 18.5h2"/>',
  tablet: '<rect x="4.5" y="2.5" width="15" height="19" rx="2"/><path d="M11 18.5h2"/>',
  other: '<circle cx="12" cy="12" r="8"/>', folder: '<path d="M3 6h6l2 2.5h10V19H3z"/>', tick: '<path d="M5 12.5l4.5 4.5L19 7.5"/>',
  file: '<path d="M6 2.5h8l4 4V21.5H6zM14 2.5v4h4"/>', files: '<path d="M8 2.5h7l4 4V17H8zM15 2.5v4h4M8 6.5H5V21.5h11V17"/>',
  film: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M10 9l5 3-5 3z"/>', photo: '<rect x="3" y="4.5" width="18" height="15" rx="2"/><circle cx="8.5" cy="9.5" r="1.6"/><path d="M4 18l5.5-5 3.5 3 3-2.5 4.5 4"/>',
  music: '<path d="M9 17.5V5l10-2v12.5"/><circle cx="6.5" cy="17.5" r="2.5"/><circle cx="16.5" cy="15.5" r="2.5"/>', text: '<path d="M6 2.5h8l4 4V21.5H6zM14 2.5v4h4M9 11h6M9 14h6M9 17h4"/>',
  zip: '<path d="M4 7.5h16V21H4zM3 3.5h18v4H3zM10 11.5h4"/>'
};
const svg = k => '<svg viewBox="0 0 24 24" aria-hidden="true">' + (icons[k] || icons.other) + "</svg>";
const looks = d => { const k = d.kind || { mac: "laptop", windows: "desktop", android: "phone", linux: "desktop" }[d.os] || "other"; return k === "desktop" && d.os !== "mac" ? "tower" : k; };
const kinds = { film: "mp4 mov mkv avi webm m4v", photo: "jpg jpeg png gif heic heif webp tiff bmp svg raw dng", music: "mp3 m4a wav flac aac ogg opus", text: "pdf doc docx txt md rtf odt pages xls xlsx csv ppt pptx key numbers html", zip: "zip rar 7z tar gz dmg iso" };
function fileIcon(name, count) {
  if (count > 1) return "files";
  const x = name.split(".").pop().toLowerCase();
  return Object.keys(kinds).find(k => kinds[k].split(" ").includes(x)) || "file";
}
const size = n => { let u = ["B", "kB", "MB", "GB", "TB"], i = 0; while (n >= 1000 && i < 4) { n /= 1000; i++; } return "\u2066" + (i && n < 10 ? n.toFixed(1) : Math.round(n)) + " " + u[i] + "\u2069"; };
const files = n => n === 1 ? T("1 file") : T("{0} files", n);
const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
const over = t => ["done", "stopped", "failed"].includes(t.state);

let noticeBase = "", noticeTimer;
function notice(s, brief) {
  if (!brief) noticeBase = s;
  $("notice").textContent = s ? E(s) : ""; $("notice").hidden = !s;
  clearTimeout(noticeTimer);
  if (brief) noticeTimer = setTimeout(() => notice(noticeBase), 7000);
}
const trouble = e => notice(e && e.message || e, true);

/* The well: rings and spokes of the classic wormhole diagram. */
const TAU = Math.PI * 2;
function shape() {
  // everything grows with the window, so a small one stays usable and a large one isn't empty
  const w = $("space").clientWidth, h = $("space").clientHeight, room = h - ($("hint").hidden ? 4 : 26);
  const big = Math.round(Math.max(52, Math.min(88, h * .2, w * .19))), names = peers.some(p => !p.online) ? 40 : 24;
  const top = big / 2 + 4, below = big / 2 + names, rx = Math.max(80, Math.min(w / 2 - 54, 420, room * 1.1));
  const ry = Math.max(34, Math.min((room - top - below) / 2, rx * .8));
  return { w, h, cx: w / 2, cy: top + ry + Math.max(0, (room - top - below - 2 * ry) / 2), rx, ry, deep: Math.min(ry * .72, 150), hole: Math.max(22, rx * .16), big };
}
const at = (s, k, a) => ({ x: s.cx + s.rx * k * Math.cos(a), y: s.cy + s.ry * k * Math.sin(a) + s.deep * Math.pow(1 - k, 2.6) });
const angle = (i, n) => (n === 1 ? -Math.PI / 2 : n === 2 ? Math.PI + i * Math.PI : -Math.PI / 2 + i * TAU / n);
const mouth = s => ({ x: s.cx, y: s.cy + s.deep * .62, rx: s.hole, ry: s.hole * .34 });
const deepest = s => s.hole / s.rx;

function draw(now) {
  const c = $("well"), s = shape(), r = devicePixelRatio || 1;
  if (c.width !== Math.round(s.w * r) || c.height !== Math.round(s.h * r)) { c.width = Math.round(s.w * r); c.height = Math.round(s.h * r); place(); if (!$("worm").hidden) seatWorm(); }
  const g = c.getContext("2d");
  g.setTransform(r, 0, 0, r, 0, 0); g.clearRect(0, 0, s.w, s.h);
  if (peers.length > 6 || !peers.length) return;
  const css = getComputedStyle(document.documentElement), ink = css.getPropertyValue("--well"), go = css.getPropertyValue("--go"), low = deepest(s), m = mouth(s);
  const spot = (k, a) => { // the rings flow into the mouth
    const p = at(s, k, a), f = Math.pow(Math.max(0, 1 - (k - low) / .45), 2), q = { x: m.x + m.rx * (k / low) * Math.cos(a), y: m.y + m.ry * (k / low) * Math.sin(a) };
    return f > 0 ? { x: p.x + (q.x - p.x) * f, y: p.y + (q.y - p.y) * f } : p;
  };
  const line = (a, b, n, f) => { g.beginPath(); for (let i = 0; i <= n; i++) { const p = f(a + (b - a) * i / n); i ? g.lineTo(p.x, p.y) : g.moveTo(p.x, p.y); } g.stroke(); };
  g.lineWidth = 1;
  for (let j = 1; j < 10; j++) {
    const k = low + (1 - low) * Math.pow(j / 9, 1.3);
    g.strokeStyle = `rgba(${ink},${j === 9 ? .6 : .3})`;
    line(0, TAU, 80, a => spot(k, a));
  }
  g.strokeStyle = `rgba(${ink},.2)`;
  for (let i = 0; i < 24; i++) line(1, low, 22, k => spot(k, i / 24 * TAU));
  g.fillStyle = css.getPropertyValue("--hole");
  g.beginPath(); g.ellipse(m.x, m.y, m.rx, m.ry, 0, 0, TAU); g.fill();
  const t = still.matches ? .5 : now / 1400;
  for (const job of jobs.values()) {
    if (job.state !== "active" && job.state !== "paused") continue;
    const i = peers.findIndex(p => p.id === job.peerID);
    if (i < 0) continue;
    const a = angle(i, peers.length);
    g.strokeStyle = g.fillStyle = go; g.lineWidth = 2.5; g.setLineDash(job.state === "paused" ? [5, 6] : []);
    line(1, low, 24, k => spot(k, a));
    g.setLineDash([]);
    if (job.state !== "active") continue;
    for (let d = 0; d < 4; d++) {
      let f = (t + d / 4) % 1; if (job.dir === "in") f = 1 - f; // away from me towards its device, or the reverse
      const p = spot(low + (1 - low) * f, a);
      g.beginPath(); g.arc(p.x, p.y, 3 + 5 * f, 0, TAU); g.fill();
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
new ResizeObserver(redraw).observe($("space"));
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", redraw);

/* The worm climbs out with what arrived, and takes down what is sent. */
let wormTimer;
function worm(way) {
  if (!peers.length || peers.length > 6 || document.hidden || !$("worm").hidden && way === "out") return;
  const w = $("worm"), s = shape();
  if (peers.length !== 2 && mouth(s).y - (s.cy - s.ry) - s.big / 2 - 22 < 50) return; // no room to come out
  w.hidden = false; w.className = ""; seatWorm(); void w.offsetWidth; w.className = way;
  clearTimeout(wormTimer); wormTimer = setTimeout(() => { w.hidden = true; }, way === "in" ? 3250 : 1950);
}
function seatWorm() {
  const s = shape(), m = mouth(s), w = $("worm"), img = w.firstElementChild;
  // with one device or three and more, one sits at the top: stay below its name
  const h = Math.max(64, Math.min(m.y - 4, 210, peers.length === 2 ? 210 : m.y - (s.cy - s.ry) - s.big / 2 - 22)), wide = h * WORM.ratio, left = m.x - wide * WORM.body;
  // the body is a third of the picture; the mouth of the well must hold it
  Object.assign(w.style, { left: "0", top: "0", width: s.w + "px", height: m.y + m.ry + "px" });
  Object.assign(img.style, { height: h + "px", left: left + "px", transformOrigin: WORM.body * 100 + "% 100%" });
  const fat = Math.max(m.rx, wide * .27);
  w.style.clipPath = `path("M0 -20H${s.w}V${m.y}H${m.x + fat}A${fat} ${m.ry} 0 0 1 ${m.x - fat} ${m.y}H0Z")`;
}
const WORM = { ratio: 418 / 460, body: .335 };

function place() {
  const s = shape(), many = peers.length > 6;
  $("ring").style.setProperty("--d", (many ? 60 : s.big) + "px");
  $("ring").classList.toggle("many", many); $("space").classList.toggle("many", many);
  [...$("ring").children].forEach((b, i) => {
    if (many) { b.style.left = b.style.top = ""; return; }
    const p = at(s, 1, angle(i, peers.length));
    b.style.left = Math.max(52, Math.min(s.w - 52, p.x)) + "px"; b.style.top = Math.max(s.big / 2 + 2, p.y) + "px";
  });
}

function showPeers() {
  const now = document.activeElement, box = now && now.closest && now.closest(".dev"), held = box && [box.dataset.id, now.className], ticks = new Set([...document.querySelectorAll(".dev .tick")].map(t => t.closest(".dev").dataset.id));
  $("ring").replaceChildren(...peers.map(p => {
    const d = el("div", "dev" + (p.online ? "" : " off")), b = el("button", "go"), i = el("i"), n = el("span", "who", p.name);
    i.innerHTML = svg(looks(p)); n.dir = "auto"; d.dataset.id = p.id;
    b.setAttribute("aria-label", p.online ? T("Send to {0}", iso(p.name)) : T("{0} is away", iso(p.name)));
    b.append(i, n); if (!p.online) b.append(el("span", "away", T("Away")));
    b.onclick = () => choose(p); d.append(b);
    if (p.online) {
      const f = el("button", "fold"); f.innerHTML = svg("folder"); f.title = T("Send a folder"); f.setAttribute("aria-label", T("Send a folder to {0}", iso(p.name)));
      f.onclick = () => pickFolder(p); d.append(f);
    }
    if (ticks.has(p.id)) d.append(tickMark());
    return d;
  }));
  if (held) { const d = [...$("ring").children].find(x => x.dataset.id === held[0]), b = d && d.querySelector("." + held[1]); if (b) b.focus(); }
  $("first").hidden = peers.length > 0;
  place(); progressRings(); showHint(); redraw();
}
function tickMark() { const t = el("div", "tick"); t.innerHTML = svg("tick"); return t; }
function ok(id) {
  const d = [...$("ring").children].find(x => x.dataset.id === id);
  if (!d) return;
  const old = d.querySelector(".tick"); if (old) old.remove();
  d.append(tickMark());
  setTimeout(() => { const n = [...$("ring").children].find(x => x.dataset.id === id), t = n && n.querySelector(".tick"); if (t) t.remove(); }, 4000);
}
function progressRings() {
  for (const d of $("ring").children) {
    const j = [...jobs.values()].find(j => j.peerID === d.dataset.id && j.state === "active");
    d.querySelector("i").style.setProperty("--p", j ? (j.total ? j.done / j.total * 100 : 100) + "%" : "0%");
  }
}
const pasteKey = () => state.platform === "darwin" ? "\u2066⌘V\u2069" : "\u2066Ctrl+V\u2069";
function showHint() {
  const on = peers.filter(p => p.online), h = $("hint");
  const t = dragging ? hovered() ? T("Drop to send to {0}", iso(hovered().name)) : T("Drop on a device")
    : !on.length ? T("Your devices aren't on this Wi-Fi right now. Open Wifihole on them.")
    : staged.length ? T("Click the device to send to.")
    : state.learned ? "" : T("Click a device, drop files, or paste with {0}.", pasteKey());
  const was = h.hidden; h.hidden = !peers.length || peers.length > 6 && !dragging || !t; h.textContent = t;
  if (was !== h.hidden) { place(); redraw(); }
  $("seen").textContent = !peers.length ? T("Not paired yet") : on.length === 1 ? T("1 device ready") : T("{0} devices ready", on.length);
}
function showMe() { $("name").textContent = state.name || "Wifihole"; showHint(); }

/* sending */
const look = () => api.SetLook(state.chosen, state.quiet, state.learned);
let sends = 0;
async function send(id, paths) {
  if (!paths || !paths.length) return;
  try { await api.Send(id, paths); clearStaged(); } catch (e) { return trouble(e); }
  if (++sends >= 3 && !state.learned) { state.learned = true; look(); showHint(); }
}
function clearStaged() { api.ClearStaged(); setStaged([]); }
let stagedTurn = 0;
async function setStaged(p) {
  const turn = ++stagedTurn, base = x => x.split(/[\\/]/).pop();
  staged = p || []; $("staged").hidden = !staged.length; showHint();
  if (!staged.length) { $("stagedPics").replaceChildren(); return; }
  const [b, s] = $("stagedText").children;
  const box = k => { const d = el("div"); d.innerHTML = svg(k); return d; };
  b.textContent = staged.length === 1 ? base(staged[0]) : T("{0} items", staged.length); s.textContent = T("Ready to send");
  $("stagedPics").replaceChildren(box(fileIcon(base(staged[0]), staged.length)));
  let l; try { l = await api.Inspect(staged); } catch (e) { return; }
  if (turn !== stagedTurn || !l) return;
  if (staged.length > 1) b.textContent = files(l.files);
  s.textContent = staged.length === 1 && l.files !== 1 ? files(l.files) + (l.more ? "+" : "") + ", " + size(l.total) : size(l.total) + (l.more ? "+" : "");
  if (l.thumbs.length) $("stagedPics").replaceChildren(...l.thumbs.map(t => { const i = el("img"); i.src = t; i.alt = ""; return i; }));
}
$("unstage").onclick = clearStaged;
function away(p) { trouble(T("{0} isn't on this Wi-Fi right now. Open Wifihole there first.", iso(p.name))); api.Refresh(); }
async function choose(p) {
  if (!p.online) return away(p);
  if (staged.length) return send(p.id, staged);
  try { send(p.id, await api.PickFiles()); } catch (e) { trouble(e); }
}
async function pickFolder(p) { try { const d = await api.PickFolder(); if (d) send(p.id, [d]); } catch (e) { trouble(e); } }
for (const b of document.querySelectorAll(".close")) b.onclick = () => b.closest("dialog").close();
const busyWithDialog = () => document.querySelector("dialog[open]");

/* dropping: the whole window helps. With one device around, anywhere will do. */
let dragging = false, hover = null, dragTimer;
function hovered() { return hover && peers.find(p => p.id === hover && p.online); }
function hoverAt(x, y) {
  const on = peers.filter(p => p.online);
  let id = on.length === 1 ? on[0].id : null, best = 95;
  if (on.length > 1) for (const d of $("ring").children) {
    if (d.classList.contains("off")) continue;
    const r = d.querySelector("i").getBoundingClientRect(), far = Math.hypot(x - r.x - r.width / 2, y - r.y - r.height / 2);
    if (far < Math.min(best, r.width * 1.05)) { best = far; id = d.dataset.id; }
  }
  return id;
}
function drag(on, x, y) {
  clearTimeout(dragTimer);
  dragging = on && peers.length > 0 && !busyWithDialog();
  hover = dragging ? hoverAt(x, y) : null;
  document.body.classList.toggle("drag", dragging);
  for (const d of $("ring").children) d.classList.toggle("over", d.dataset.id === hover);
  showHint();
  if (dragging) dragTimer = setTimeout(() => drag(false), 900); // the drag left the window without saying so
}
addEventListener("dragover", e => { e.preventDefault(); if ([...e.dataTransfer.types].includes("Files")) drag(true, e.clientX, e.clientY); });
addEventListener("dragleave", e => { if (!e.relatedTarget) drag(false); });
addEventListener("drop", e => { e.preventDefault(); lastDrop = { x: e.clientX, y: e.clientY, at: Date.now() }; drag(false); });
let lastDrop = null;

/* pasting */
let pasteAt = 0;
async function took(p) { try { const l = await p; if (l && l.length) setStaged(l); } catch (e) { trouble(e); } }
const pasteOff = e => !peers.length || busyWithDialog() || e.target.closest && e.target.closest("input") || Date.now() - pasteAt < 400;
addEventListener("keydown", e => {
  if (state.platform !== "darwin" || !e.metaKey || e.key.toLowerCase() !== "v" && e.code !== "KeyV" || pasteOff(e)) return;
  e.preventDefault(); pasteAt = Date.now(); took(api.Paste());
});
addEventListener("paste", e => { // Windows: the window can read a picture itself
  if (pasteOff(e)) return;
  e.preventDefault(); pasteAt = Date.now();
  const types = [...e.clipboardData.types], pic = !types.includes("text/plain") && [...e.clipboardData.files].find(f => f.type === "image/png");
  if (state.platform === "darwin" || !pic || pic.name !== "image.png") return took(api.Paste());
  const r = new FileReader(); r.onload = () => took(api.PastePicture(r.result.split(",")[1])); r.readAsDataURL(pic);
});

/* transfers */
function speed(j) {
  const now = performance.now();
  if (!j.mark) { j.mark = { t: now, d: j.done }; return; }
  const dt = (now - j.mark.t) / 1000;
  if (dt > 1) { const v = (j.done - j.mark.d) / dt; j.rate = j.rate ? j.rate * .6 + v * .4 : v; j.mark = { t: now, d: j.done }; }
}
const left = j => j.rate > 0 ? (j.total - j.done) / j.rate : null;
function leftText(j) {
  const s = left(j);
  if (s == null) return "";
  if (s < 5) return T("A few seconds left");
  if (s < 55) return T("{0} s left", Math.ceil(s / 5) * 5);
  if (s < 90) return T("About a minute left");
  if (s < 3300) return T("{0} min left", Math.round(s / 60));
  return s < 5400 ? T("About an hour left") : T("{0} h left", Math.round(s / 3600));
}
const stopping = new Map(); // cancelled, but Undo still works
function cancel(j) {
  const s = left(j);
  if (j.state === "connecting" || j.state === "active" && s != null && s < 10) return api.Cancel(j.id); // no time to change your mind
  stopping.set(j.id, setTimeout(() => { stopping.delete(j.id); api.Cancel(j.id); }, 5000));
  row(jobs.get(j.id));
}
function undo(j) { clearTimeout(stopping.get(j.id)); stopping.delete(j.id); row(jobs.get(j.id)); }

function row(j) {
  if (!j) return;
  let r = document.getElementById("j" + j.id);
  if (!r) {
    r = el("div", "job"); r.id = "j" + j.id;
    const pic = el("div", "pic"), what = el("div", "what"), b = el("b"); b.dir = "auto";
    pic.innerHTML = svg(fileIcon(j.title, j.count));
    what.append(b, el("p")); r.append(pic, what, el("div", "acts"), el("progress")); $("log").prepend(r);
    while ($("log").children.length > 30) { const x = $("log").lastChild; jobs.delete(x.id.slice(1)); x.remove(); }
  }
  if ((j.dir === "out" || j.state === "done") && !r.dataset.pic && j.count === 1) {
    r.dataset.pic = "1";
    api.Thumb(j.id).then(t => { if (t) { const i = el("img"); i.src = t; i.alt = ""; r.firstChild.replaceChildren(i); } }, () => {});
  }
  r.title = (j.dir === "in" ? T("From {0}", j.peer) : T("To {0}", j.peer)) + "\n" + j.title;
  const going = stopping.has(j.id) && !over(j), who = iso(j.peer);
  if (over(j) && stopping.has(j.id)) { clearTimeout(stopping.get(j.id)); stopping.delete(j.id); }
  r.className = "job " + (["done", "failed", "paused"].includes(j.state) ? j.state : "");
  const [, what, acts, bar] = r.children, [b, p] = what.children;
  b.textContent = j.count > 1 && /^\d+ files$/.test(j.title) ? files(j.count) : j.title;
  bar.hidden = j.state !== "active" && j.state !== "paused"; bar.max = j.total || 1; bar.value = j.total ? j.done : 1;
  const target = j.dir === "in" ? T("From {0}", who) : T("To {0}", who);
  if (going) p.textContent = T("Stopping…");
  else if (j.state === "connecting") p.textContent = target + ". " + T("Connecting…");
  else if (j.state === "active") { speed(j); p.textContent = T("{0} of {1}", size(j.done), size(j.total)) + (state.lang === "ar" ? "، " : ", ") + (leftText(j) || target); }
  else if (j.state === "paused") p.textContent = T("Paused at {0}. It continues when {1} is back on the Wi-Fi.", size(j.done), who);
  else if (j.state === "done") p.textContent = j.dir === "in" ? T("{0} from {1}", size(j.total), who) : T("{0} sent to {1}", size(j.total), who);
  else p.textContent = j.error.includes(j.peer) ? E(j.error) : target + ". " + E(j.error);
  const want = going ? ["Undo"] : !over(j) ? ["Cancel"] : j.state === "done" ? j.dir === "in" ? j.paths && j.paths.length === 1 && j.count === 1 ? ["Open", "Show"] : ["Show"] : [] : j.dir === "out" ? ["Retry"] : [];
  // keep the same buttons while progress ticks, so a click always lands
  if (acts.dataset.now !== want + state.lang) {
    acts.dataset.now = want + state.lang;
    acts.replaceChildren(...want.map(w => {
      const x = el("button", "", T(w));
      x.onclick = async () => { const c = jobs.get(j.id); try { w === "Undo" ? undo(c) : w === "Cancel" ? cancel(c) : await api[w](j.id); } catch (e) { trouble(e); } };
      return x;
    }));
  }
}
let fresh = false; // false while the list is being filled at the start
function onTransfer(t) {
  const old = jobs.get(t.id);
  if (old && old.seq >= t.seq) return;
  if (old && old.state === "active") { t.mark = old.mark; t.rate = old.rate; }
  jobs.set(t.id, t); row(t); progressRings(); redraw(); showClear();
  if (!fresh || old && old.state === t.state) return;
  if (t.state === "active" && t.dir === "out" && (!old || old.state === "connecting")) worm("out");
  if (t.state === "done") { ok(t.peerID); if (t.dir === "in") { worm("in"); api.Chime(); } }
}
const showClear = () => $("clear").hidden = ![...jobs.values()].some(over);
$("clear").onclick = () => {
  api.ClearList();
  for (const j of [...jobs.values()]) if (over(j)) { jobs.delete(j.id); const r = document.getElementById("j" + j.id); if (r) r.remove(); }
  showClear();
};

/* the lock: Go refuses everything behind it, this only covers the window */
let leftAt = 0;
function showLock() {
  if ($("lock").hidden === !state.locked) return;
  $("lock").hidden = !state.locked;
  for (const x of document.querySelectorAll("body > :not(#lock):not(script)")) x.inert = !!state.locked;
  if (!state.locked) return;
  for (const d of document.querySelectorAll("dialog[open]")) d.close();
  for (const id of [...jobs.keys()]) if (!stopping.has(id)) jobs.delete(id);
  $("log").replaceChildren(); setStaged([]); showClear();
  $("lockError").hidden = true; $("lockOpen").focus();
  if (document.hasFocus()) unlock();
}
let unlocking = false;
async function unlock() {
  if (unlocking || !state.locked) return;
  unlocking = true; $("lockError").hidden = true;
  try { if (await api.Unlock()) await fillAll(); } catch (e) { $("lockError").textContent = E(e); $("lockError").hidden = false; }
  setTimeout(() => { unlocking = false; }, 800); // the system's question takes the focus and gives it back
}
$("lockOpen").onclick = unlock;
addEventListener("blur", () => { leftAt = Date.now(); });
const lockIfAway = async () => { if (state.lock && !state.locked && leftAt && !document.hasFocus() && Date.now() - leftAt > 300000 && await api.Lock()) reload(); };
setInterval(lockIfAway, 15000);
addEventListener("focus", async () => {
  if (state.lock && !state.locked && leftAt && Date.now() - leftAt > 300000 && await api.Lock()) await reload();
  leftAt = 0; if (state.locked) unlock();
});

/* a device that another one brought in waits for a yes on this one */
const later = new Set();
let asked = null;
function setDevices(l) {
  everyone = l || []; peers = everyone.filter(d => !d.ask);
  if ($("ask").open && !everyone.some(d => d.ask && d.id === asked)) $("ask").close();
  askNext();
}
const whoBrought = d => d.out ? T("{0} removed it. It's paused until you decide. If you didn't do that yourself, keep it, and remove {0} instead.", d.by ? iso(d.by) : T("One of your devices")) : d.by ? T("{0} added it. Approve it only if it's yours. If you don't know it, remove it, and {0} too.", iso(d.by)) : T("One of your devices added it. Approve it only if it's yours.");
function askNext() {
  const d = everyone.find(d => d.ask && !later.has(d.id));
  if (!d || busyWithDialog() || state.locked) return;
  asked = d.id; $("askTitle").textContent = d.out ? T("Remove “{0}” here too?", iso(d.name)) : T("Is “{0}” yours?", iso(d.name)); $("askYes").textContent = d.out ? T("Keep") : T("Approve"); $("askText").textContent = whoBrought(d); $("ask").showModal();
}
$("ask").addEventListener("close", () => { if (asked) later.add(asked); asked = null; setTimeout(askNext, 0); });
$("askYes").onclick = async () => { const id = asked; $("ask").close(); try { await api.Approve(id); } catch (e) { trouble(e); } };
$("askNo").onclick = async () => { const id = asked; $("ask").close(); try { await api.Remove(id); } catch (e) { trouble(e); } };
for (const d of document.querySelectorAll("dialog")) if (d.id !== "ask") d.addEventListener("close", () => setTimeout(askNext, 0));

/* pairing */
function showPair(p) {
  const was = pair.stage; pair = p;
  if (p.stage === "off") { if ($("pairing").open) $("pairing").close(); return; }
  const who = iso(p.peer);
  const text = { looking: [T("Pair a device"), p.found.length ? T("Choose your other device. Its name shows once you're connected.") : T("On your other device, open Wifihole and choose Pair a device too. It will show up here.")],
    code: [T("Is this the number on {0} too?", who), T("If both screens show the same number, they are talking straight to each other.")],
    waiting: [T("Now confirm on {0}", who), T("Choose Yes, pair there as well.")],
    done: [T("Paired with {0}", who), T("That's it. From now on, files between them arrive without asking.")],
    error: [T("Not paired"), E(p.error)] }[p.stage];
  $("pairTitle").textContent = text[0]; $("pairText").textContent = text[1];
  $("pairCode").hidden = p.stage !== "code" && p.stage !== "waiting";
  $("pairCode").textContent = p.code.slice(0, 3) + " " + p.code.slice(3);
  $("pairFound").replaceChildren(...(p.stage === "looking" ? p.found : []).map(d => {
    const li = el("li"), b = el("button"), n = el("span", "", T(d.name)); n.dir = "auto"; b.innerHTML = svg(looks(d)); b.append(n);
    b.onclick = () => { b.disabled = true; api.PairPick(d.id); }; li.append(b); return li;
  }));
  if (was !== p.stage || !$("pairRow").children.length) {
    const btn = (t, f, c) => { const b = el("button", c || "", T(t)); b.onclick = f; return b; };
    const stop = () => { api.PairStop(); $("pairing").close(); };
    $("pairRow").replaceChildren(...{ looking: [btn("Cancel", stop)], waiting: [btn("Cancel", stop)],
      code: [btn("No", () => api.PairConfirm(false)), btn("Yes, pair", () => api.PairConfirm(true), "main")],
      done: [btn("Pair another", () => api.PairStart()), btn("Done", () => $("pairing").close(), "main")],
      error: [btn("Close", stop), btn("Try again", () => api.PairStart(), "main")] }[p.stage]);
  }
  if (!$("pairing").open) { for (const d of document.querySelectorAll("dialog[open]")) d.close(); $("pairing").showModal(); }
}
$("add").onclick = $("firstPair").onclick = () => api.PairStart();
$("pairing").addEventListener("cancel", () => { if (pair.stage !== "done") api.PairStop(); });

/* settings */
let sureDo = null;
function sure(title, text, yes, f) { $("sureTitle").textContent = title; $("sureText").textContent = text; $("sureYes").textContent = yes; sureDo = f; $("sure").showModal(); }
$("sureYes").onclick = async () => { $("sure").close(); await tryPref(sureDo, "devError"); if (!everyone.length) $("devices").close(); };
async function tryPref(f, where = "prefError") {
  $(where).hidden = true;
  try { await f(); } catch (x) { $(where).textContent = E(x); $(where).hidden = false; }
  await reload(); fillPrefs();
}
function fillPrefs() {
  $("prefName").value = state.name; $("prefFolder").textContent = state.folder.replace(/^\/Users\/[^/]+(?=\/)/, "~"); $("prefFolder").title = state.folder; $("prefLogin").checked = state.login; $("prefMenu").checked = state.menu;
  $("prefLock").checked = state.lock; $("lockName").textContent = state.platform === "darwin" ? T("Lock with Touch ID") : T("Lock with Windows Hello");
  $("prefLang").value = state.chosen; $("prefSound").checked = !state.quiet;
  $("menuBox").hidden = state.platform !== "windows"; $("menuMac").hidden = state.platform !== "darwin";
  showRenew();
  $("openMine").hidden = !everyone.length; $("mineCount").textContent = everyone.length;
  $("mine").replaceChildren(...everyone.map(p => {
    const li = el("li"), s = el("span", "", p.name), b = el("button", "", T("Remove")); s.dir = "auto"; s.append(el("small", "", p.out ? T("Paused. Removed by {0}", p.by ? iso(p.by) : T("One of your devices")) : p.ask ? p.by ? T("Not approved. Added by {0}", iso(p.by)) : T("Not approved") : p.online ? T("Ready") : T("Away")));
    li.innerHTML = svg(looks(p)); b.setAttribute("aria-label", T("Remove {0}", iso(p.name)));
    b.onclick = () => sure(T("Remove {0}?", iso(p.name)), T("It can no longer send to or receive from any of your devices."), T("Remove"), () => api.Remove(p.id));
    if (p.ask) { const y = el("button", "main", p.out ? T("Keep") : T("Approve")); y.onclick = () => tryPref(() => api.Approve(p.id), "devError"); li.append(s, y, b); } else li.append(s, b);
    return li;
  }));
}
async function reload() { const s = await api.State(), was = state.lang; state = s; showLock(); setDevices(s.devices); $("firstText").textContent = s.renewed ? T("Every pair of devices now has a key of its own, so your devices need pairing once more. Update Wifihole on all of them first.") : T("Open Wifihole on your phone or other computer, on this same Wi-Fi. You only do this once."); if (was !== s.lang) speak(); showMe(); showPeers(); }
$("settings").onclick = async () => { $("prefError").hidden = true; await reload(); if (["newest", "idle"].includes(renew.at)) renew = { at: "idle" }; fillPrefs(); $("prefs").showModal(); };
$("openMine").onclick = () => { $("devError").hidden = true; $("prefs").close(); $("devices").showModal(); };
$("devBack").onclick = () => { $("devices").close(); $("prefs").showModal(); };
$("forget").onclick = () => sure(T("Forget all devices?"), T("This computer leaves your other devices and must be paired again."), T("Forget all"), () => api.ForgetAll());
$("prefName").onchange = e => tryPref(() => api.SetName(e.target.value));
$("prefLock").onchange = e => { const on = e.target.checked; e.target.checked = !on; tryPref(() => api.SetLock(on)); };
$("prefLogin").onchange = e => tryPref(() => api.SetLogin(e.target.checked));
$("prefMenu").onchange = e => tryPref(() => api.SetMenu(e.target.checked));
$("prefSound").onchange = e => tryPref(async () => { state.quiet = !e.target.checked; await look(); if (!state.quiet) api.Chime(); });
$("prefLang").onchange = e => tryPref(async () => { state.chosen = e.target.value; await look(); setTimeout(() => { for (const j of jobs.values()) row(j); notice(noticeBase); }, 50); });
$("prefChange").onclick = () => tryPref(() => api.ChangeFolder());

/* updates: only this button ever asks GitHub */
let renew = { at: "idle" };
function showRenew(r) {
  if (r) renew = r;
  const { at, version, notes, error, percent } = renew, b = $("renewDo");
  $("renew").className = error ? "bad" : "";
  $("renew").firstElementChild.textContent = error ? E(error) : { idle: T("Version {0}", state.version), checking: T("Checking…"), newest: T("Version {0} is the newest.", state.version),
    found: T("Version {0} is available.", version) + (notes ? "\n" + notes : ""), loading: T("Downloading {0}%", percent || 0), starting: T("Restarting…") }[at];
  b.hidden = ["checking", "loading", "starting"].includes(at);
  b.textContent = at === "found" ? T("Update now") : T("Check for updates"); b.className = at === "found" ? "main" : "";
}
$("renewDo").onclick = async () => {
  if (renew.at === "found") {
    const was = renew; showRenew({ at: "loading" });
    try { await api.InstallUpdate(); showRenew({ at: "starting" }); } catch (e) { showRenew({ ...was, error: e }); }
    return;
  }
  showRenew({ at: "checking" });
  try { const f = await api.CheckUpdate(); showRenew(f ? { at: "found", ...f } : { at: "newest" }); } catch (e) { showRenew({ at: "idle", error: e }); }
};

async function fillAll() {
  await reload();
  notice(state.notice || noticeBase);
  if (state.staged && state.staged.length) setStaged(state.staged);
  fresh = false; (state.jobs || []).forEach(onTransfer); fresh = true;
}
addEventListener("contextmenu", e => { if (!e.target.closest("input")) e.preventDefault(); });
(async function () {
  await loadWords();
  const rt = window.runtime;
  rt.EventsOn("devices", p => { setDevices(p); showPeers(); if (($("prefs").open && !$("prefs").contains(document.activeElement)) || $("devices").open) fillPrefs(); });
  rt.EventsOn("pair", showPair);
  rt.EventsOn("staged", setStaged);
  rt.EventsOn("transfer", onTransfer);
  rt.EventsOn("notice", s => notice(s));
  rt.EventsOn("update", p => { if (renew.at === "loading") showRenew({ at: "loading", percent: p }); });
  rt.OnFileDrop((x, y, paths) => {
    if (!paths || !paths.length || busyWithDialog()) return;
    const at = lastDrop && Date.now() - lastDrop.at < 3000 ? lastDrop : { x, y }, id = hoverAt(at.x, at.y); lastDrop = null;
    drag(false);
    id ? send(id, paths) : setStaged(paths);
  }, false);
  await fillAll();
})();
