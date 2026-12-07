"use strict";
const $ = (id) => document.getElementById(id);
async function report(redacted) {
  const r = await fetch("/api/diagnostics?format=text&redact=" + (redacted ? "1" : "0"));
  if (!r.ok) throw new Error(r.statusText);
  return r.text();
}
async function show() {
  try { $("d-text").textContent = await report(!$("d-full").checked); }
  catch (e) { $("d-text").textContent = "Could not load: " + e.message; }
}
async function copy() {
  const text = await report(true);
  try { await navigator.clipboard.writeText(text); }
  catch (e) { // older browsers: copy through a hidden textarea
    const ta = document.createElement("textarea"); ta.value = text; document.body.append(ta); ta.select();
    document.execCommand("copy"); ta.remove();
  }
  $("d-msg").textContent = "Redacted report copied (" + text.length + " characters).";
}
$("d-full").addEventListener("change", show);
$("d-refresh").addEventListener("click", show);
$("d-copy").addEventListener("click", () => copy().catch((e) => { $("d-msg").textContent = "Copy failed: " + e.message; }));
show();
