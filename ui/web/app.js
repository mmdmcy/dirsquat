// dirsquat's page: polls the server for the scan and the zoomed folder's
// treemap rectangles, and draws them on a canvas the way the original app did.
"use strict";

const $ = (id) => document.getElementById(id);
const el = {
  path: $("path"), browse: $("browse"), scan: $("scan"), cancel: $("cancel"), reveal: $("reveal"), quit: $("quit"),
  spinner: $("spinner"), message: $("message"), counts: $("counts"), free: $("free"),
  list: $("list"), crumbs: $("crumbs"), box: $("canvasbox"), canvas: $("map"), legend: $("legend"),
  tip: $("tip"), menu: $("menu"), picker: $("picker"), ended: $("ended"),
};
const ctx = el.canvas.getContext("2d");

let zoom = 0;          // the folder the map shows
let selected = null;   // the selected node, or null
let hovered = null;    // the node under the pointer
let state = null;      // the last answer of /api/state
let byId = new Map();  // child id -> child of the zoomed folder
let gone = false;
let pathTouched = false;

// ---- talking to the server ----

let inflight = false, again = false, timer = 0;

async function api(path, body) {
  const opt = body === undefined ? {} : {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
  };
  let r;
  try {
    r = await fetch(path, opt);
  } catch (e) {
    end();
    throw e;
  }
  if (!r.ok) throw new Error(await r.text());
  return r.status === 204 ? null : r.json();
}

async function refresh() {
  if (gone) return;
  if (inflight) { again = true; return; }
  inflight = true;
  clearTimeout(timer);
  const box = el.box.getBoundingClientRect();
  try {
    const s = await api(`/api/state?zoom=${zoom}&w=${box.width}&h=${box.height}`);
    apply(s);
  } catch (e) {
    // A failed poll leaves the last picture; the next one tries again.
  } finally {
    inflight = false;
  }
  if (again) { again = false; refresh(); return; }
  if (state && state.status === "running") timer = setTimeout(refresh, 100);
}

function apply(s) {
  state = s;
  if (!pathTouched && !el.path.value) el.path.value = s.startPath;
  const running = s.status === "running";
  el.spinner.hidden = !running;
  el.message.textContent = s.message;
  el.counts.textContent = running || s.files > 0
    ? `${s.files} files · ${s.dirs} dirs · ${s.bytesText} · ${s.elapsedText}` : "";
  el.free.textContent = s.free || "";
  el.scan.disabled = running;
  el.cancel.disabled = !running;
  el.reveal.disabled = !s.tree;
  if (s.tree) zoom = s.tree.zoom;
  byId = new Map((s.tree ? s.tree.children : []).map((c) => [c.id, c]));
  renderCrumbs();
  renderList();
  renderLegend();
  draw();
}

// ---- actions, as in the original ----

async function startScan() {
  const r = await api("/api/scan", { path: el.path.value });
  if (r && r.started) {
    zoom = 0; selected = null; hovered = null; state = null;
  }
  refresh();
}

// Double-click: a folder with something in it becomes the map; anything else
// is selected.
function zoomTo(id) {
  const c = byId.get(id);
  if (c && c.zoomable) { zoom = id; selected = id; } else { selected = id; }
  refresh();
}

function zoomOut() {
  if (state && state.tree && state.tree.parent != null) { zoom = state.tree.parent; refresh(); }
}

async function reveal(id) {
  await api("/api/reveal", { id });
  refresh();
}

function end() {
  gone = true;
  el.ended.hidden = false;
}

el.scan.addEventListener("click", startScan);
el.path.addEventListener("input", () => { pathTouched = true; });
el.path.addEventListener("keydown", (e) => { if (e.key === "Enter" && !el.scan.disabled) startScan(); });
el.cancel.addEventListener("click", async () => { await api("/api/cancel", {}); refresh(); });
el.reveal.addEventListener("click", () => reveal(selected ?? zoom));
el.quit.addEventListener("click", async () => { try { await api("/api/quit", {}); } catch {} end(); });

// ---- breadcrumbs, list and legend ----

function renderCrumbs() {
  el.crumbs.replaceChildren();
  if (!state || !state.tree) {
    el.crumbs.append(span("No scan yet.", "weak"));
    return;
  }
  state.tree.crumbs.forEach((c, i) => {
    if (i > 0) el.crumbs.append(span("›"));
    const b = document.createElement("button");
    b.type = "button";
    b.textContent = c.name;
    if (c.id === state.tree.zoom) b.className = "cur";
    b.addEventListener("click", () => { zoom = c.id; selected = c.id; refresh(); });
    el.crumbs.append(b);
  });
}

function renderList() {
  const top = el.list.scrollTop;
  el.list.replaceChildren();
  if (!state || !state.tree) {
    const p = document.createElement("p");
    p.textContent = "Scan a folder to see contents.";
    el.list.append(p);
    return;
  }
  const frag = document.createDocumentFragment();
  for (const c of state.tree.children) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "row" + (c.id === selected ? " sel" : "");
    b.dataset.id = c.id;
    b.textContent = `[${c.dir ? "dir" : "file"}] ${c.name}  —  ${c.sizeText} (${c.pct}%)`;
    b.title = b.textContent;
    frag.append(b);
  }
  el.list.append(frag);
  el.list.scrollTop = top;
}

function rowId(e) {
  const b = e.target.closest(".row");
  return b ? Number(b.dataset.id) : null;
}
el.list.addEventListener("click", (e) => {
  const id = rowId(e);
  if (id == null) return;
  selected = id;
  for (const r of el.list.querySelectorAll(".row")) r.classList.toggle("sel", Number(r.dataset.id) === id);
  draw();
});
el.list.addEventListener("dblclick", (e) => { const id = rowId(e); if (id != null) zoomTo(id); });
el.list.addEventListener("contextmenu", (e) => {
  const id = rowId(e);
  if (id == null) return;
  e.preventDefault();
  openMenu(id, e.clientX, e.clientY);
});

let menuFor = null;
function openMenu(id, x, y) {
  menuFor = id;
  const c = byId.get(id);
  el.menu.querySelector('[data-act="zoom"]').hidden = !(c && c.dir);
  el.menu.hidden = false;
  const r = el.menu.getBoundingClientRect();
  el.menu.style.left = Math.min(x, innerWidth - r.width - 4) + "px";
  el.menu.style.top = Math.min(y, innerHeight - r.height - 4) + "px";
}
el.menu.addEventListener("click", (e) => {
  const act = e.target.dataset.act;
  const id = menuFor;
  el.menu.hidden = true;
  if (act === "reveal") { selected = id; reveal(id); }
  if (act === "zoom") zoomTo(id);
});
document.addEventListener("pointerdown", (e) => { if (!el.menu.contains(e.target)) el.menu.hidden = true; });
document.addEventListener("keydown", (e) => { if (e.key === "Escape") el.menu.hidden = true; });

function renderLegend() {
  el.legend.replaceChildren(span("Extensions:", "weak"));
  for (const l of (state && state.tree && state.tree.legend) || []) {
    const item = span("", "item");
    const sw = span("", "sw");
    sw.style.background = l.color;
    item.append(sw, document.createTextNode(`${l.name} (${l.sizeText})`));
    el.legend.append(item);
  }
}

function span(text, cls) {
  const s = document.createElement("span");
  s.textContent = text;
  if (cls) s.className = cls;
  return s;
}

// ---- the treemap ----

function hex(c) { return [1, 3, 5].map((i) => parseInt(c.slice(i, i + 2), 16)); }
function css([r, g, b]) { return `rgb(${r},${g},${b})`; }
const lighten = (c, d) => c.map((v) => Math.min(255, v + d));
// The border: each channel times 0.55 in single precision, cut to an integer.
const F55 = Math.fround(0.55);
const darken = (c) => c.map((v) => Math.trunc(Math.fround(v * F55)));

function draw() {
  const dpr = devicePixelRatio || 1;
  const w = el.box.clientWidth, h = el.box.clientHeight;
  if (el.canvas.width !== Math.round(w * dpr) || el.canvas.height !== Math.round(h * dpr)) {
    el.canvas.width = Math.round(w * dpr);
    el.canvas.height = Math.round(h * dpr);
  }
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.fillStyle = "#1c1e22";
  ctx.fillRect(0, 0, w, h);
  if (!state || !state.tree) {
    ctx.fillStyle = "#a0a0a0";
    ctx.font = "16px system-ui, sans-serif";
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.fillText("Scan a folder to visualize disk usage", w / 2, h / 2);
    return;
  }
  ctx.textAlign = "left";
  ctx.textBaseline = "top";
  ctx.font = "11px system-ui, sans-serif";
  for (const [id, x, y, rw, rh] of state.tree.rects) {
    const c = byId.get(id);
    if (!c) continue;
    let fill = hex(c.color);
    if (id === selected) fill = lighten(fill, 40);
    else if (id === hovered) fill = lighten(fill, 25);
    const sx = x + 0.5, sy = y + 0.5, sw = Math.max(0, rw - 1), sh = Math.max(0, rh - 1);
    ctx.fillStyle = css(fill);
    roundRect(sx, sy, sw, sh, 1);
    ctx.fill();
    if (sw > 1 && sh > 1) {
      ctx.strokeStyle = css(darken(fill));
      ctx.lineWidth = 1;
      roundRect(sx + 0.5, sy + 0.5, sw - 1, sh - 1, 1);
      ctx.stroke();
    }
    if (rw > 48 && rh > 18) {
      ctx.save();
      ctx.beginPath();
      ctx.rect(x, y, rw, rh);
      ctx.clip();
      ctx.fillStyle = "#fff";
      ctx.fillText(c.name, x + 4, y + 2);
      ctx.fillText(c.sizeText, x + 4, y + 15);
      ctx.restore();
    }
  }
}

function roundRect(x, y, w, h, r) {
  ctx.beginPath();
  if (ctx.roundRect) ctx.roundRect(x, y, w, h, r); else ctx.rect(x, y, w, h);
}

function rectAt(px, py) {
  if (!state || !state.tree) return null;
  for (const [id, x, y, w, h] of state.tree.rects) {
    if (px >= x && px <= x + w && py >= y && py <= y + h) return id;
  }
  return null;
}

function pointer(e) {
  const r = el.canvas.getBoundingClientRect();
  return [e.clientX - r.left, e.clientY - r.top];
}

function childPath(c) {
  const t = state.tree;
  const sep = t.zoomPath.endsWith(t.sep) || t.zoomPath.endsWith("/") ? "" : t.sep;
  return t.zoomPath + sep + c.name;
}

el.canvas.addEventListener("mousemove", (e) => {
  const id = rectAt(...pointer(e));
  if (id !== hovered) { hovered = id; draw(); }
  const c = id == null ? null : byId.get(id);
  if (!c) { el.tip.hidden = true; return; }
  el.tip.textContent = `${childPath(c)}\n${c.sizeText}\n${c.dir ? "folder" : "file"}`;
  el.tip.hidden = false;
  const tw = el.tip.offsetWidth, th = el.tip.offsetHeight;
  let tx = e.clientX + 14, ty = e.clientY + 16;
  if (tx + tw > innerWidth - 4) tx = Math.max(4, e.clientX - tw - 10);
  if (ty + th > innerHeight - 4) ty = Math.max(4, e.clientY - th - 10);
  el.tip.style.left = tx + "px";
  el.tip.style.top = ty + "px";
});
el.canvas.addEventListener("mouseleave", () => { hovered = null; el.tip.hidden = true; draw(); });
el.canvas.addEventListener("click", (e) => {
  const id = rectAt(...pointer(e));
  if (id != null) { selected = id; renderList(); draw(); }
});
el.canvas.addEventListener("dblclick", (e) => {
  const id = rectAt(...pointer(e));
  if (id != null) zoomTo(id);
});
el.canvas.addEventListener("contextmenu", (e) => { e.preventDefault(); zoomOut(); });

let resizeTimer = 0;
new ResizeObserver(() => {
  draw();
  clearTimeout(resizeTimer);
  resizeTimer = setTimeout(refresh, 60);
}).observe(el.box);

// ---- the folder picker ----

let pickerPath = "";

async function pickerOpen(path) {
  let d;
  try { d = await api("/api/dirs?path=" + encodeURIComponent(path)); } catch { return; }
  pickerPath = d.path;
  $("pk-where").textContent = d.path;
  $("pk-up").disabled = !d.parent;
  $("pk-up").onclick = () => pickerOpen(d.parent);
  const err = $("pk-error");
  err.hidden = !d.error;
  err.textContent = d.error ? "Cannot list this folder: " + d.error : "";
  const places = $("pk-places");
  places.replaceChildren();
  for (const p of d.places) {
    const b = document.createElement("button");
    b.type = "button";
    b.textContent = p.name;
    b.onclick = () => pickerOpen(p.path);
    places.append(b);
  }
  const list = $("pk-list");
  list.replaceChildren();
  const sep = d.path.endsWith("/") || d.path.endsWith("\\") ? "" : (d.path.includes("\\") && !d.path.includes("/") ? "\\" : "/");
  for (const name of d.dirs.slice().sort((a, b) => a.localeCompare(b))) {
    const li = document.createElement("li");
    const b = document.createElement("button");
    b.type = "button";
    b.textContent = "▸ " + name;
    b.onclick = () => pickerOpen(d.path + sep + name);
    li.append(b);
    list.append(li);
  }
  if (!d.dirs.length && !d.error) {
    const li = document.createElement("li");
    li.append(span("No folders here.", "weak"));
    li.style.padding = "3px 8px";
    list.append(li);
  }
  if (!el.picker.open) el.picker.showModal();
}

el.browse.addEventListener("click", () => pickerOpen(el.path.value.trim()));
$("pk-cancel").addEventListener("click", () => el.picker.close());
$("pk-ok").addEventListener("click", () => {
  el.path.value = pickerPath;
  pathTouched = true;
  el.picker.close();
});

// ---- staying alive, and ending ----

setInterval(() => { if (!gone) api("/api/ping", {}).catch(() => {}); }, 10000);
addEventListener("pagehide", () => { navigator.sendBeacon("/api/bye"); });

refresh();
