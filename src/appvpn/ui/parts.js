// Pieces shared by the pages. Everything here is pure: values in, HTML out. The
// banner is in banner.js, what depends on the provider in providers.js.
//
// A page is an object:
//
//   export const overview = {
//     title: "Overview",                 // sidebar
//     ownStatus: true,                   // it shows the status itself: no notice about it under the header
//     init: () => ({ open: false }),     // its own values, kept in ui.overview
//     enter(ctx) {},                     // the page opens: load what it needs here, never in render
//     render: (state, ui) => "<header>...", // pure
//     on: { click: { reconnect(el, ctx, event) {} } } // by event, then by data-action
//   };
//
// Events: click, input, change, submit, keydown, dragover, dragleave, drop, on
// the closest [data-action]. A new page is added to PAGES in frame.js.
//
// ctx: state, ui, render(), refresh(), go("apps"),
//   change(path, body)  POST; the error goes to ui.error; resolves to true or false
//   send(path, body)    POST; rejects with { message, code, retryAfter, status }
//   request(path, body, { read: "text" })  for an answer that is not the state
//   confirm(content, run)  see dialog.js
// ui: stale, busy, testing, error, errorCode, and one object by page.
//
// In the HTML:
//   data-region="name"  replaced alone when it changes. Put each card in one.
//   data-key="name"     on each control: keeps the focus, and what is typed
//                       (never write a typed value in the HTML).
//   data-scroll="name"  a list that scrolls inside a region.
//   data-live="polite"  read by screen readers when its text changes, or
//                       "assertive" for errors. Never aria-live nor role=alert.
//   data-quiet          a part of it that is not read, such as a countdown.
// Every text and attribute from outside goes through esc.

import { mark } from "./logos.js";
import { FILES, signKind } from "./providers.js";

const ICONS = {
  shield: "M12 3l8 3v6c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V6l8-3zM9 12l2 2 4-4",
  overview: "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z",
  location: "M12 21s7-6.2 7-12a7 7 0 1 0-14 0c0 5.8 7 12 7 12zM12 11.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z",
  apps: "M4 5h16v4H4zM4 11h16v4H4zM4 17h16v2H4z",
  settings: "M10.4 5.6L10.6 3.1L13.4 3.1L13.6 5.6L15.4 6.3L17.3 4.7L19.3 6.7L17.7 8.6L18.4 10.4L20.9 10.6L20.9 13.4L18.4 13.6" +
    "L17.7 15.4L19.3 17.3L17.3 19.3L15.4 17.7L13.6 18.4L13.4 20.9L10.6 20.9L10.4 18.4L8.6 17.7L6.7 19.3L4.7 17.3L6.3 15.4L5.6 13.6" +
    "L3.1 13.4L3.1 10.6L5.6 10.4L6.3 8.6L4.7 6.7L6.7 4.7L8.6 6.3zM12 9.2a2.8 2.8 0 1 0 0 5.6 2.8 2.8 0 0 0 0-5.6z",
  tick: "M5 12l5 5 9-10",
  lock: "M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 0 1 7 0v3",
  warning: "M12 4L2.5 20h19L12 4zM12 10v4.5M12 17.2v.1",
  question: "M9 9a3 3 0 1 1 4.2 2.8c-.8.4-1.2 1-1.2 1.9M12 17.4v.1",
  spinner: "M12 3a9 9 0 1 0 9 9",
  dash: "M6 12h12",
  stop: "M7 7h10v10H7z",
  file: "M14 3H6v18h12V7zM14 3v4h4",
  globe: "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c2.5 2.6 3.8 5.7 3.8 9s-1.3 6.4-3.8 9c-2.5-2.6-3.8-5.7-3.8-9S9.5 5.6 12 3z",
  back: "M15 6l-6 6 6 6",
  search: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-3.5-3.5"
};
// One stroke width per size: 12 in chips, 16 in controls, 20 in the sidebar
// and the verdicts, 18 in notices, 22 in the banner, 26 for the logo, 32 in an
// empty page.
const STROKES = { 12: 2.6, 16: 2, 18: 2, 20: 1.8, 22: 2.2, 24: 1.8, 26: 2, 32: 1.6 };

export function esc(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
}

// icon is decorative: the word beside it says the same.
export function icon(name, size) {
  if (!ICONS[name] || !STROKES[size]) throw new Error("no icon " + name + " in size " + size);
  return `<svg${name === "spinner" ? ' class="spin"' : ""} width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" ` +
    `stroke="currentColor" stroke-width="${STROKES[size]}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` +
    `<path d="${ICONS[name]}"></path></svg>`;
}

// logo is the mark of a provider, beside its name. One without a mark, such as
// a provider of a newer version, has the first letters of its name.
export function logo(id, name, size) {
  try {
    return mark(id, size);
  } catch {
    const letters = String(name ?? "").trim().split(/\s+/).slice(0, 2).map((word) => [...word][0]).join("").toUpperCase();
    return `<span class="mono" aria-hidden="true">${esc(letters)}</span>`;
  }
}

// ---------- Fields of a token, a key or a login ----------

// secretInput is a field whose id is also its data-key and its data-action.
// value is for what the state has, never for what is typed. No name: a form sent
// by the browser itself would have nothing to put in the address.
// describedBy: ids. more: HTML of other attributes.
// new-password for every secret, not current-password nor off, which browsers
// ignore there: the window has the address of FygoOS, and a browser would fill
// in the password of the NAS.
export function secretInput({ id, type = "password", describedBy = [], invalid = false, checking = false, value = "", grow = false, more = "" }) {
  const ids = describedBy.filter(Boolean).join(" ");
  return `<input class="input${grow ? " grow" : ""}" id="${id}" type="${type}" autocomplete="${type === "password" ? "new-password" : "off"}" spellcheck="false"` +
    `${type === "text" ? ' autocapitalize="none" autocorrect="off"' : ""} data-action="${id}" data-key="${id}"${more}` +
    `${value ? ` value="${esc(value)}"` : ""}${ids ? ` aria-describedby="${ids}"` : ""}${invalid ? ' aria-invalid="true"' : ""}${checking ? " readonly" : ""}>`;
}

// loginInputs are the fields of a username and a password. at is the one that
// error is about: "username", "password", "both" (the provider does not say
// which) or "" for neither. An error about the username alone goes under it, any
// other under the password.
export function loginInputs({ username, password, error, at, checking, usernameHelp = "", passwordHelp = "" }) {
  const alone = at === "username", both = at === "both";
  return [
    secretInput({ type: "text", ...username, checking, invalid: alone || both,
      describedBy: [error && alone && username.id + "-error", error && both && password.id + "-error", usernameHelp && username.id + "-help"] }),
    secretInput({ ...password, checking, invalid: at === "password" || both,
      describedBy: [error && !alone && password.id + "-error", passwordHelp && password.id + "-help"] })
  ];
}

// readLogin is what to send, or what is missing. A space may be part of a
// password: it is never trimmed.
export function readLogin(typedName, password) {
  const username = typedName.trim();
  if (!username) return { error: "Enter your username.", at: "username" };
  if (!password) return { error: "Enter your password.", at: "password" };
  return { body: { username, password } };
}

// ---------- Chips ----------

// tone: "" (neutral), ok, warn, bad or now.
export function chip(tone, iconName, word) {
  return `<span class="chip${tone ? " " + tone : ""}">${iconName ? icon(iconName, 12) : ""}${esc(word)}</span>`;
}

const APP_CHIPS = {
  protected: ["ok", "tick", "Protected"], blocked: ["warn", "lock", "Blocked"], exposed: ["bad", "warning", "Exposed"],
  stopped: ["", "stop", "Stopped"], off: ["", "dash", "Not using VPN"]
};

// appChip is the status of one app of state.apps.
export function appChip(app, ui) {
  if (app.docker) return '<span class="muted small">Docker app, not supported yet</span>';
  if (app.recovered && !app.selected) return chip("warn", "warning", "Choose again");
  if (app.missing) return chip("", "dash", "Not found");
  if (!app.running) return chip(...APP_CHIPS.stopped);
  if (!app.selected) return chip(...APP_CHIPS.off);
  return !ui.stale && Object.hasOwn(APP_CHIPS, app.protection) ? chip(...APP_CHIPS[app.protection]) : chip("", "question", "Unknown");
}

// ---------- Notices, headers, controls ----------

// off is for the controls that send a change.
export function off(ui) { return ui.busy || ui.stale ? " disabled" : ""; }

// NO_APP is said when the list of apps is empty.
export const NO_APP = { title: "No app can use the VPN yet",
  text: "Apps with full access to the NAS can't use it. Install another app from the App Center and it will appear here." };

// retryButton: app.js handles it, on every page.
export const retryButton = '<button type="button" class="btn primary" data-action="retry" data-key="retry">Try again</button>';

// fileButton chooses a new file: see fileChosen in dialog.js.
export function fileButton(state, ui) {
  const { accept, others } = FILES[signKind(state)];
  return `<label class="btn"><input type="file" class="sr" accept="${accept}"${others ? " multiple" : ""} data-action="replace-file" data-key="replace-file"${off(ui)}>Replace file</label>`;
}

// notice. tone: "" (red), warn or info. more: HTML after the text, not
// read by screen readers. action: HTML of one button or link.
export function notice(text, { tone = "", more = "", action = "" } = {}) {
  return `<div class="notice${tone ? " " + tone : ""}">${icon(tone === "info" ? "question" : "warning", 18)}<p class="grow" data-live="${tone ? "polite" : "assertive"}">` +
    `${esc(text)}${more ? ` <span data-quiet>${more}</span>` : ""}</p>${action}</div>`;
}

// changeError is the error of the last change, if any.
export function changeError(ui) { return ui.error ? notice(ui.error) : ""; }

// fieldError goes under a field that has aria-describedby="id".
export function fieldError(id, text) {
  return text ? `<p class="error" id="${id}" data-live="assertive">${icon("warning", 16)}<span>${esc(text)}</span></p>` : "";
}

// header is the first thing of a page: the notices of the window go under it.
export function header(title, right = "") {
  return `<header class="top"><h1>${esc(title)}</h1><div class="grow"></div>${right}</header>`;
}

// brand is the header of a page without a sidebar.
export function brand(right = "") {
  return `<header class="top brand"><span class="logo">${icon("shield", 26)}</span><span>App VPN</span><div class="grow"></div>${right}</header>`;
}

// ---------- Cards of Settings ----------

export function setCard(name, title, body, kind = "") {
  return `<section class="card setcard${kind}" aria-labelledby="${name}-title" data-region="${name}">` +
    `<h2 class="lbl" id="${name}-title">${title}</h2>${body}</section>`;
}

// toggle is a switch, whose key is also its action. label, text: ids.
export function toggle(ui, key, label, text, on, locked = false) {
  return `<button type="button" class="switch" role="switch" aria-checked="${!!on}" aria-labelledby="${label}" aria-describedby="${text}" ` +
    `data-action="${key}" data-key="${key}"${locked ? " disabled" : off(ui)}></button>`;
}

// option is a switch beside its title and its text (HTML).
export function option(ui, key, title, text, on, locked = false) {
  return `<div class="setting"><div class="grow"><b id="${key}-label">${title}</b><span class="muted" id="${key}-text">${text}</span></div>` +
    `${toggle(ui, key, key + "-label", key + "-text", on, locked)}</div>`;
}

// ---------- Values ----------

export const NONE = '<span aria-hidden="true">-</span><span class="sr">Not available</span>';

export function bytes(n) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < units.length - 1) { n /= 1000; i++; }
  return (i === 0 ? Math.round(n) : Number(n.toFixed(1))) + " " + units[i];
}

// count(2, "app") is "2 apps"; count(2, "city", "cities").
export function count(n, one, many = one + "s") { return n + " " + (n === 1 ? one : many); }

export function duration(seconds) {
  const s = Math.max(0, Math.round(seconds)), m = Math.floor(s / 60);
  if (s < 60) return s + " s";
  if (m < 60) return m + " min" + (m < 10 && s % 60 ? " " + s % 60 + " s" : "");
  return Math.floor(m / 60) + " h" + (m % 60 ? " " + m % 60 + " min" : "");
}
export function age(seconds) { return duration(seconds) + " ago"; }
export function ago(seconds) { return seconds < 10 ? "just now" : age(seconds); }
export function until(seconds) { return seconds <= 0 ? "Trying again…" : "Next try in " + duration(Math.ceil(seconds)) + "."; }

// Times that go on by themselves: "3 h 12 min", "12 min ago", "Next try in
// 30 s.". The text is filled in the window; t is what the API sends, or ms.
export const time = (name, t) => `<span class="num" data-${name}="${esc(t)}" data-quiet></span>`;
export function since(t) { return time("since", t); }
export function agoTime(t) { return time("ago", t); }
export function countdown(t) { return time("until", t); }

// place is "France, Paris", "" when not known.
export function place({ country, city } = {}) { return [country, city].filter(Boolean).join(", "); }
