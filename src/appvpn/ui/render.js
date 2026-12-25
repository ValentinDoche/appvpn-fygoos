// Puts the HTML of the pages in the window. Only what changed is replaced, so
// that a refresh every 2 s disturbs neither the focus, the scroll, what is
// being typed, nor a screen reader.
//
// An element with data-region="name" (unique in the page) is replaced alone,
// when its content changed. What is around the regions should rarely change: it
// replaces everything. A region holds no other region.

import { age, ago, duration, until } from "./parts.js";

const boxes = new WeakMap(); // element: { frame, regions } shown now
let wanted = null; // data-key of the control that had the focus, "" for one without
const spoken = { polite: [], assertive: [] };

// patch shows html in box. Call settle once all the boxes are up to date.
export function patch(box, html) {
  const next = split(html), old = boxes.get(box);
  boxes.set(box, next);
  if (!old || old.frame !== next.frame) {
    replace(box, html);
    return;
  }
  for (const el of box.querySelectorAll("[data-region]")) {
    const now = next.regions.get(el.dataset.region), was = old.regions.get(el.dataset.region);
    if (!now || !was) continue;
    const active = el === document.activeElement;
    if (now.attrs !== was.attrs) copyAttributes(el, now.el);
    if (active && el.disabled) focusLater(el.dataset.key); // the browser drops it
    if (now.html !== was.html) replace(el, now.html);
  }
}

function split(html) {
  const t = document.createElement("template"), regions = new Map();
  t.innerHTML = html;
  for (const el of t.content.querySelectorAll("[data-region]")) {
    const copy = el.cloneNode(false);
    regions.set(el.dataset.region, { html: el.innerHTML, attrs: copy.outerHTML, el: copy });
    el.innerHTML = "";
    for (const a of [...el.attributes]) if (a.name !== "data-region") el.removeAttribute(a.name);
  }
  return { frame: t.innerHTML, regions };
}

function copyAttributes(el, from) {
  for (const a of [...el.attributes]) if (!from.hasAttribute(a.name)) el.removeAttribute(a.name);
  for (const a of from.attributes) if (el.getAttribute(a.name) !== a.value) el.setAttribute(a.name, a.value);
}

const TYPED = "input[data-key]:not([type=file], [type=checkbox], [type=radio])";

function replace(el, html) {
  const active = document.activeElement, had = el !== active && el.contains(active);
  const caret = had && active.matches(TYPED) ? [active.selectionStart, active.selectionEnd] : null;
  const scrolls = [...el.querySelectorAll("[data-scroll]")].map((e) => [e.dataset.scroll, e.scrollTop]);
  const typed = [...el.querySelectorAll(TYPED)].map((e) => [e.dataset.key, e.value]);
  const top = el.scrollTop;
  el.innerHTML = html;
  el.scrollTop = top;
  for (const [name, y] of scrolls) {
    const e = el.querySelector('[data-scroll="' + CSS.escape(name) + '"]');
    if (e) e.scrollTop = y;
  }
  for (const [key, value] of typed) {
    const e = byKey(el, key);
    if (e && e.matches(TYPED)) e.value = value;
  }
  if (!had) return;
  wanted = active.dataset.key || "";
  const e = byKey(el, wanted);
  if (caret && e && e.matches(TYPED) && document.hasFocus()) {
    e.focus({ preventScroll: true });
    if (caret[0] !== null) e.setSelectionRange(...caret);
  }
}

function byKey(root, key) {
  return key ? root.querySelector('[data-key="' + CSS.escape(key) + '"]') : null;
}

// reach makes a list a stop of the keyboard while it scrolls, and only then: at
// some sizes the page scrolls instead (app.css). Never while it has the focus,
// which would be lost.
export function reach(root) {
  for (const el of root.querySelectorAll('[data-scroll="apps"]')) {
    const scrolls = el.scrollHeight > el.clientHeight && getComputedStyle(el).overflowY !== "visible";
    if (scrolls) el.setAttribute("tabindex", "0");
    else if (el !== document.activeElement) el.removeAttribute("tabindex");
  }
}

// focusLater gives the focus to the control with this data-key at the next settle.
export function focusLater(key) { wanted = key || ""; }

// settle gives the focus back and updates the times. root is what the user can
// act on; fallback gets the focus when the control is gone.
export function settle(root, fallback) {
  // Without the focus of the window, focus() would take it from FygoOS.
  if (wanted !== null && document.hasFocus()) {
    const active = document.activeElement, el = byKey(root, wanted);
    if (active && active !== document.body && !active.disabled) {
      wanted = null; // restored already, or the user moved on
    } else if (!el || !el.disabled) { // disabled while a change runs: wait for it
      wanted = null;
      (el || fallback)?.focus({ preventScroll: true });
    }
  }
  tick(root);
}

// tick updates the times shown: see since, agoTime and countdown in parts.js.
export function tick(root) {
  const now = Date.now(), at = (v) => new Date(isNaN(v) ? v : Number(v)).getTime();
  const show = (name, text) => {
    for (const el of root.querySelectorAll("[data-" + name + "]")) {
      const s = text(at(el.dataset[name]));
      if (el.textContent !== s) el.textContent = s;
    }
  };
  show("since", (t) => duration((now - t) / 1000));
  show("ago", (t) => ago((now - t) / 1000));
  show("age", (t) => age((now - t) / 1000));
  show("until", (t) => until((t - now) / 1000));
}

// speak copies the text of the data-live elements to the live regions of
// index.html, which are never replaced. Only what is new is read: the banner is
// not read again because a leak test ended.
export function speak(root) {
  for (const kind of ["polite", "assertive"]) {
    const texts = [...root.querySelectorAll('[data-live="' + kind + '"]')].map((el) => {
      const copy = el.cloneNode(true);
      copy.querySelectorAll("[data-quiet]").forEach((q) => q.remove());
      return copy.textContent.trim();
    });
    const old = spoken[kind], fresh = texts.filter((t) => !old.includes(t));
    spoken[kind] = texts;
    if (fresh.length || old.some((t) => !texts.includes(t))) document.getElementById("live-" + kind).textContent = fresh.join(" ");
  }
}
