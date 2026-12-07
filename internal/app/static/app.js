"use strict";
const $ = (id) => document.getElementById(id);
let cfg = null, meta = null, editing = null;

async function api(method, path, body) {
  const opt = { method, headers: { "X-Love-Thunder": "1" } };
  if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
  const r = await fetch(path, opt);
  const j = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(j.error || r.statusText);
  return j;
}
function el(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "class") e.className = v; else if (k.startsWith("on")) e.addEventListener(k.slice(2), v); else e.setAttribute(k, v);
  }
  for (const k of kids) if (k != null) e.append(k);
  return e;
}
const pct = (x) => Math.round(x * 100) + "%";
function bars(steps, cls = "bars") {
  const b = el("span", { class: cls });
  for (const s of steps.slice(0, 50)) { const i = el("i"); i.style.height = Math.max(4, s * 100) + "%"; b.append(i); }
  return b;
}

// ---------- status ----------
const langNames = { Chinese: "Chinese (Simplified)", TChinese: "Chinese (Traditional)", HChinese: "Chinese (HChinese)" };
function langLabel(l) { return langNames[l] || l; }
function pill(id, text, state) { const p = $(id); p.textContent = text; p.className = "pill " + state; }
async function refreshStatus() {
  try {
    const s = await api("GET", "/api/status");
    $("version").textContent = s.version;
    const w = s.wt;
    if (!w.connected) pill("pill-wt", "War Thunder: not running", "warn");
    else if (w.inBattle) pill("pill-wt", `War Thunder: in battle (${w.army || "?"}${w.streak ? ", streak " + w.streak : ""})`, "ok");
    else pill("pill-wt", "War Thunder: hangar", "warn");
    $("wt-detail").textContent = (w.connected ? "Connected to " + s.wtUrl + (w.error ? " - " + w.error : "") : "Game not running: 8111 answers only while War Thunder runs") +
      (w.hudLang ? "  |  kill feed language: " + langLabel(w.hudLang) : "") +
      (s.nickname ? "" : "  |  Set your nickname, or kills cannot be matched.");
    const l = s.lovense;
    const n = (l.toys || []).filter((t) => t.connected).length;
    if (l.mode === "mock") pill("pill-lov", "Lovense: dry-run", "warn");
    else if (l.ok) pill("pill-lov", `Lovense: ${n} toy${n === 1 ? "" : "s"}`, n ? "ok" : "warn");
    else pill("pill-lov", "Lovense: not reachable", "bad");
    $("lov-detail").textContent = l.url + (l.error ? " - " + l.error : "") + (s.lastError ? "  |  last send: " + s.lastError : "");
    renderToys(l.toys || []);
    if (s.stopped) pill("pill-out", "Output: STOPPED", "bad");
    else if (!s.enabled) pill("pill-out", "Output: disabled", "warn");
    else pill("pill-out", "Output: armed", "ok");
    $("arm").classList.toggle("hidden", !s.stopped);
    $("cfgpath").textContent = s.configPath;
    showUpdate(s.update);
  } catch (e) {
    pill("pill-wt", "panel offline", "bad");
  }
}
let toysKey = "";
function renderToys(toys) {
  const key = JSON.stringify(toys) + JSON.stringify(cfg?.settings.toys);
  if (key === toysKey) return;
  toysKey = key;
  const ul = $("toys"); ul.textContent = "";
  if (!toys.length) { ul.append(el("li", { class: "muted" }, "No toys found.")); return; }
  const sel = new Set(cfg?.settings.toys || []);
  for (const t of toys) {
    const cb = el("input", { type: "checkbox" }); cb.checked = sel.has(t.id);
    cb.addEventListener("change", () => {
      const s = new Set(cfg.settings.toys || []);
      cb.checked ? s.add(t.id) : s.delete(t.id);
      cfg.settings.toys = [...s]; save();
    });
    ul.append(el("li", {}, cb, el("span", {}, (t.nickName || t.name || "toy") + " "), el("code", { class: "muted" }, t.id),
      el("span", { class: "bat" }, (t.connected ? "on" : "off") + (t.battery ? " - " + t.battery + "%" : ""))));
  }
}

// ---------- settings ----------
function fillSettings() {
  const s = cfg.settings;
  $("s-enabled").checked = s.enabled;
  $("s-intensity").value = s.intensity; $("o-intensity").textContent = pct(s.intensity);
  $("s-cap").value = s.cap; $("o-cap").textContent = pct(s.cap);
  $("s-maxdur").value = s.maxDurationSec; $("s-minint").value = s.minIntervalMs;
  $("s-presets").checked = s.allowPresets;
  $("v-enabled").checked = !!cfg.verboseLog;
  $("c-nick").value = cfg.wt.nickname || "";
  $("c-wthost").value = cfg.wt.host; $("c-wtport").value = cfg.wt.port;
  $("c-wtlang").value = cfg.wt.language || "";
  const L = cfg.lovense;
  $("c-lovhost").value = L.host; $("c-lovport").value = L.port; $("c-lovhttps").checked = L.https;
  $("c-lovmode").value = L.mock ? "mock" : (L.host === "127.0.0.1" && L.port === 30010 && L.https) ? "pc" : (L.port === 20010 && !L.https) ? "lan" : "custom";
  lovModeUI();
}
function lovModeUI() {
  const m = $("c-lovmode").value;
  for (const id of ["c-lovhost", "c-lovport", "c-lovhttps"]) $(id).disabled = m === "mock" || m === "pc";
}
$("c-lovmode").addEventListener("change", () => {
  const m = $("c-lovmode").value;
  if (m === "pc") { $("c-lovhost").value = "127.0.0.1"; $("c-lovport").value = 30010; $("c-lovhttps").checked = true; }
  if (m === "lan") { if ($("c-lovhost").value === "127.0.0.1") $("c-lovhost").value = ""; $("c-lovport").value = 20010; $("c-lovhttps").checked = false; $("c-lovhost").focus(); }
  lovModeUI();
});
function readSettings() {
  const s = cfg.settings;
  s.enabled = $("s-enabled").checked;
  s.intensity = +$("s-intensity").value; s.cap = +$("s-cap").value;
  s.maxDurationSec = +$("s-maxdur").value; s.minIntervalMs = +$("s-minint").value;
  s.allowPresets = $("s-presets").checked;
}
let saveTimer = null;
function saveSoon() { clearTimeout(saveTimer); saveTimer = setTimeout(save, 300); }
async function save() {
  try { cfg = await api("PUT", "/api/config", cfg); renderRules(); refreshStatus(); return true; }
  catch (e) { alert("Not saved: " + e.message); return false; }
}
for (const id of ["s-enabled", "s-presets", "s-maxdur", "s-minint"]) $(id).addEventListener("change", () => { readSettings(); save(); });
for (const [id, out] of [["s-intensity", "o-intensity"], ["s-cap", "o-cap"]]) {
  $(id).addEventListener("input", () => { $(out).textContent = pct(+$(id).value); readSettings(); saveSoon(); });
}
$("save-conn").addEventListener("click", async () => {
  cfg.wt.nickname = $("c-nick").value.trim();
  cfg.wt.host = $("c-wthost").value.trim() || "127.0.0.1"; cfg.wt.port = +$("c-wtport").value || 8111;
  cfg.wt.language = $("c-wtlang").value;
  cfg.lovense.mock = $("c-lovmode").value === "mock";
  cfg.lovense.host = $("c-lovhost").value.trim() || "127.0.0.1";
  cfg.lovense.port = +$("c-lovport").value || 30010; cfg.lovense.https = $("c-lovhttps").checked;
  if (await save()) { fillSettings(); api("POST", "/api/toys/refresh"); setTimeout(refreshStatus, 1500); }
});
$("toys-refresh").addEventListener("click", () => { api("POST", "/api/toys/refresh"); setTimeout(refreshStatus, 1500); });

// ---------- stop ----------
async function panic() { await api("POST", "/api/stop").catch(() => {}); refreshStatus(); }
$("stop").addEventListener("click", panic);
document.addEventListener("keydown", (e) => { if (e.key === "Escape" && !document.querySelector("dialog[open]")) panic(); });
$("arm").addEventListener("click", async () => { await api("POST", "/api/arm"); refreshStatus(); });

// ---------- rules ----------
function when(r) {
  let s = r.event;
  if (r.target) s += " [" + r.target + "]";
  if (r.minStreak) s += " streak>=" + r.minStreak;
  if (r.minValue != null) s += " >=" + r.minValue;
  if (r.maxValue != null) s += " <=" + r.maxValue;
  return s;
}
function does(r) {
  const a = r.action, span = el("span");
  if (a.type === "function") span.append(`${a.function} ${pct(a.strength)} ${a.durationSec}s`);
  else if (a.type === "pattern") span.append(bars(a.steps.map((x) => x * (a.strength || 1))), ` ${a.durationSec}s`);
  else if (a.type === "preset") span.append(`preset ${a.preset} ${a.durationSec}s`);
  else span.append("stop");
  if (a.scale) span.append(el("span", { class: "sub" }, `x by ${a.scale.by} ${a.scale.from}..${a.scale.to} -> ${a.scale.min}..${a.scale.max}`));
  if (r.cooldownMs) span.append(el("span", { class: "sub" }, `cooldown ${r.cooldownMs / 1000}s`));
  return span;
}
function renderRules() {
  const tb = $("rules"); tb.textContent = "";
  for (const r of cfg.rules) {
    const cb = el("input", { type: "checkbox", title: "enabled" }); cb.checked = r.enabled;
    cb.addEventListener("change", () => { r.enabled = cb.checked; save(); });
    tb.append(el("tr", { class: r.enabled ? "" : "off" },
      el("td", {}, cb),
      el("td", { class: "name" }, r.name || r.id, el("span", { class: "sub" }, r.id)),
      el("td", {}, el("span", { class: "tag" }, when(r))),
      el("td", {}, does(r)),
      el("td", {}, String(r.priority)),
      el("td", { class: "btns" },
        el("button", { class: "ghost small", onclick: () => testRule(r.id) }, "Test"), " ",
        el("button", { class: "ghost small", onclick: () => openEditor(r) }, "Edit"))));
  }
}
async function testRule(id) {
  try { await api("POST", "/api/test", { id }); } catch (e) { alert(e.message); }
}
$("rule-reset").addEventListener("click", async () => {
  if (!confirm("Replace all rules with the defaults?")) return;
  cfg.rules = await api("GET", "/api/defaults"); save();
});
$("rule-add").addEventListener("click", () => openEditor({
  id: "rule-" + Date.now().toString(36), name: "New rule", enabled: true, event: "kill", priority: 40,
  action: { type: "function", function: "Vibrate", strength: 0.4, durationSec: 1 } }, true));
$("rule-export").addEventListener("click", () => {
  $("json-text").value = JSON.stringify(cfg.rules, null, 2); $("json-error").textContent = ""; $("jsondlg").showModal();
});
$("json-save").addEventListener("click", async () => {
  try {
    const rs = JSON.parse($("json-text").value);
    const old = cfg.rules; cfg.rules = rs;
    try { cfg = await api("PUT", "/api/config", cfg); } catch (e) { cfg.rules = old; throw e; }
    renderRules(); $("jsondlg").close();
  } catch (e) { $("json-error").textContent = e.message; }
});

// ---------- editor ----------
const num = (id) => { const v = $(id).value; return v === "" ? null : +v; };
function openEditor(r, isNew = false) {
  editing = { orig: r, isNew };
  const a = r.action || {}, sc = a.scale || {};
  $("ed-title").textContent = isNew ? "New rule" : "Edit rule";
  $("e-id").value = r.id; $("e-id").readOnly = !isNew;
  $("e-name").value = r.name || ""; $("e-event").value = r.event; $("e-target").value = r.target || "";
  $("e-enabled").checked = r.enabled; $("e-minstreak").value = r.minStreak || "";
  $("e-minvalue").value = r.minValue ?? ""; $("e-maxvalue").value = r.maxValue ?? "";
  $("e-priority").value = r.priority ?? 40; $("e-cooldown").value = r.cooldownMs || "";
  $("e-type").value = a.type || "function"; $("e-function").value = a.function || "Vibrate";
  $("e-preset").value = a.preset || "pulse";
  $("e-strength").value = a.strength ?? 1; $("o-estr").textContent = pct(+$("e-strength").value);
  $("e-duration").value = a.durationSec ?? 1; $("e-loopon").value = a.loopOnSec || ""; $("e-loopoff").value = a.loopOffSec || "";
  $("e-steps").value = (a.steps || []).map((x) => +x.toFixed(2)).join(", "); $("e-stepms").value = a.stepMs || 150;
  $("e-scaleby").value = sc.by || ""; $("e-sfrom").value = sc.from ?? ""; $("e-sto").value = sc.to ?? "";
  $("e-smin").value = sc.min ?? ""; $("e-smax").value = sc.max ?? "";
  $("ed-delete").classList.toggle("hidden", isNew); $("ed-test").classList.toggle("hidden", isNew);
  $("ed-error").textContent = "";
  editorUI(); $("editor").showModal();
}
function editorUI() {
  const t = $("e-type").value;
  document.querySelectorAll("#editor [data-for]").forEach((n) => n.classList.toggle("hidden", !n.dataset.for.split(" ").includes(t)));
  const by = $("e-scaleby").value;
  document.querySelectorAll("#editor [data-scale]").forEach((n) => n.classList.toggle("hidden", !by));
  $("o-estr").textContent = pct(+$("e-strength").value);
  const p = $("e-preview"); p.textContent = "";
  for (const s of parseSteps()) { const i = el("i"); i.style.height = Math.max(2, s * (+$("e-strength").value || 1) * 100) + "%"; p.append(i); }
}
function parseSteps() { return $("e-steps").value.split(/[,;\s]+/).filter(Boolean).map(Number).filter((x) => !isNaN(x)).map((x) => Math.max(0, Math.min(1, x))); }
for (const id of ["e-type", "e-scaleby", "e-strength", "e-steps"]) $(id).addEventListener("input", editorUI);
function readEditor() {
  const t = $("e-type").value;
  const r = {
    id: $("e-id").value.trim(), name: $("e-name").value.trim(), enabled: $("e-enabled").checked,
    event: $("e-event").value, priority: num("e-priority") ?? 0, action: { type: t, durationSec: num("e-duration") ?? 1 },
  };
  if ($("e-target").value) r.target = $("e-target").value;
  if (num("e-minstreak")) r.minStreak = num("e-minstreak");
  if (num("e-minvalue") != null) r.minValue = num("e-minvalue");
  if (num("e-maxvalue") != null) r.maxValue = num("e-maxvalue");
  if (num("e-cooldown")) r.cooldownMs = num("e-cooldown");
  const a = r.action;
  if (t === "function" || t === "pattern") { a.function = $("e-function").value; a.strength = +$("e-strength").value; }
  if (t === "function") { if (num("e-loopon")) a.loopOnSec = num("e-loopon"); if (num("e-loopoff")) a.loopOffSec = num("e-loopoff"); }
  if (t === "pattern") { a.steps = parseSteps(); a.stepMs = num("e-stepms") ?? 150; }
  if (t === "preset") a.preset = $("e-preset").value;
  if ($("e-scaleby").value) a.scale = { by: $("e-scaleby").value, from: num("e-sfrom") ?? 0, to: num("e-sto") ?? 1, min: num("e-smin") ?? 1, max: num("e-smax") ?? 1 };
  return r;
}
$("ed-save").addEventListener("click", async () => {
  const r = readEditor(), old = cfg.rules;
  cfg.rules = editing.isNew ? [...old, r] : old.map((x) => (x === editing.orig ? r : x));
  try { cfg = await api("PUT", "/api/config", cfg); renderRules(); $("editor").close(); }
  catch (e) { cfg.rules = old; $("ed-error").textContent = e.message; }
});
$("ed-delete").addEventListener("click", async () => {
  if (!confirm("Delete this rule?")) return;
  cfg.rules = cfg.rules.filter((x) => x !== editing.orig);
  if (await save()) $("editor").close();
});
$("ed-test").addEventListener("click", () => testRule(editing.orig.id));

// ---------- log ----------
const logEl = $("log");
function addLog(e) {
  if (e.kind === "skip" && !$("log-skips").checked) return;
  logEl.querySelector(".empty")?.remove();
  const t = new Date(e.time);
  const li = el("li", { class: e.kind }, el("time", {}, t.toLocaleTimeString()), el("span", { class: "k" }, e.kind), el("span", {}, e.text));
  const stick = logEl.scrollTop + logEl.clientHeight >= logEl.scrollHeight - 20;
  logEl.append(li);
  while (logEl.children.length > 300) logEl.firstChild.remove();
  if (stick) logEl.scrollTop = logEl.scrollHeight;
}
async function loadLog() {
  logEl.textContent = "";
  const all = await api("GET", "/api/log");
  if (!all.length) logEl.append(el("li", { class: "empty" }, "Nothing yet. Start a battle, or use Test / Simulate."));
  all.forEach(addLog);
}
$("log-skips").addEventListener("change", loadLog);
function stream() {
  const es = new EventSource("/api/stream");
  es.onmessage = (m) => addLog(JSON.parse(m.data));
  es.onerror = () => { es.close(); setTimeout(stream, 3000); };
}
$("sim-go").addEventListener("click", async () => {
  const ev = { type: $("sim-type").value, target: $("sim-target").value, value: +$("sim-value").value, streak: +$("sim-streak").value };
  try { await api("POST", "/api/simulate", ev); } catch (e) { alert(e.message); }
});

// ---------- updates ----------
let updateHidden = sessionStorage.getItem("lt-update-hidden") || "";
function showUpdate(u) {
  if (!u) return;
  const show = u.available && u.latest !== updateHidden;
  $("update-banner").classList.toggle("hidden", !show);
  if (u.available) {
    $("update-text").textContent = `Love Thunder ${u.latest} is out (you have ${u.current}).`;
    if (/^https:\/\/github\.com\//.test(u.url)) $("update-link").href = u.url;
  }
  $("up-repo").textContent = u.repo;
  $("up-enabled").checked = u.enabled;
  const when = u.checked && !u.checked.startsWith("0001") ? "last checked " + new Date(u.checked).toLocaleString() : "not checked yet";
  $("up-detail").textContent = (u.available ? u.latest + " available, " : u.latest ? "up to date, " : "") + when + (u.error ? " - " + u.error : "");
}
$("update-dismiss").addEventListener("click", () => {
  updateHidden = $("update-text").textContent.split(" ")[2]; sessionStorage.setItem("lt-update-hidden", updateHidden);
  $("update-banner").classList.add("hidden");
});
$("v-enabled").addEventListener("change", () => { cfg.verboseLog = $("v-enabled").checked; save(); });
$("up-enabled").addEventListener("change", () => { cfg.updateCheck = $("up-enabled").checked; save(); });
$("up-now").addEventListener("click", async () => {
  $("up-detail").textContent = "checking...";
  try { showUpdate(await api("POST", "/api/update/check")); } catch (e) { $("up-detail").textContent = e.message; }
});

// ---------- autostart ----------
function showAutostart(st) {
  $("as-enabled").checked = st.enabled; $("as-enabled").disabled = !st.supported;
  $("as-detail").textContent = st.supported ? "Uses " + st.method + (st.error ? " - " + st.error : "") : "Not supported on this system.";
}
async function loadAutostart() { try { showAutostart(await api("GET", "/api/autostart")); } catch (e) { $("as-detail").textContent = e.message; } }
$("as-enabled").addEventListener("change", async () => {
  const want = $("as-enabled").checked;
  $("as-enabled").disabled = true; $("as-detail").textContent = "Saving... (Flatpak may ask you to allow background running)";
  try { showAutostart(await api("PUT", "/api/autostart", { enabled: want })); }
  catch (e) { await loadAutostart(); $("as-detail").textContent += "  |  Not changed: " + e.message; }
});

// ---------- first-run notice ----------
function noticeUI() { $("notice-ok").disabled = !($("notice-adult").checked && $("notice-accept").checked); }
$("notice-adult").addEventListener("change", noticeUI);
$("notice-accept").addEventListener("change", noticeUI);
$("notice").addEventListener("cancel", (e) => e.preventDefault()); // Esc must not skip it
$("notice-ok").addEventListener("click", async () => {
  try { await api("POST", "/api/notice", { adult: true, accept: true }); $("notice").close(); }
  catch (e) { $("notice-error").textContent = e.message; }
});

// ---------- boot ----------
(async function boot() {
  meta = await api("GET", "/api/meta");
  for (const t of meta.events) { $("e-event").append(el("option", {}, t)); $("sim-type").append(el("option", {}, t)); }
  for (const f of meta.functions) $("e-function").append(el("option", { value: f }, `${f} (0-${meta.ranges[f]})`));
  for (const p of meta.presets) $("e-preset").append(el("option", {}, p));
  for (const l of meta.languages || []) $("c-wtlang").append(el("option", { value: l }, langLabel(l)));
  loadAutostart();
  const st = await api("GET", "/api/status");
  if (!st.notice) $("notice").showModal();
  cfg = await api("GET", "/api/config");
  fillSettings(); renderRules();
  await loadLog(); stream();
  refreshStatus(); setInterval(refreshStatus, 2000);
})();
