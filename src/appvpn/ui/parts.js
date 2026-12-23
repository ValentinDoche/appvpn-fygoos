// Pieces of HTML shared by the pages.
import { isStale, state, ui } from "./core.js";

export var ICONS = {
  shield: "M12 3l8 3v6c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V6l8-3z",
  check: "M9 12l2 2 4-4",
  overview: "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z",
  location: "M12 21s7-6.2 7-12a7 7 0 1 0-14 0c0 5.8 7 12 7 12zM12 11.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z",
  apps: "M4 5h16v4H4zM4 11h16v4H4zM4 17h16v2H4z",
  back: "M15 6l-6 6 6 6",
  search: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-3.5-3.5",
  tick: "M5 12l5 5 9-10",
  cross: "M10 10l4 4M14 10l-4 4",
  dash: "M6 12h12"
};

export function esc(s) {
  return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) {
    return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
  });
}
// One stroke width per size.
const STROKES = { 12: 2.6, 14: 2.2, 16: 2, 18: 2, 20: 1.8, 22: 2.2, 24: 1.8, 26: 2, 32: 1.6 };

export function icon(name, size) {
  return '<svg width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="none" ' +
    'stroke="currentColor" stroke-width="' + STROKES[size] + '" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    '<path d="' + ICONS[name] + '"></path></svg>';
}
export function shield(size) {
  return '<svg width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="' + STROKES[size] +
    '" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="' +
    ICONS.shield + '"></path><path d="' + ICONS.check + '"></path></svg>';
}
export function bytes(n) {
  var u = ["B", "KB", "MB", "GB", "TB"], i = 0;
  while (n >= 1000 && i < u.length - 1) { n /= 1000; i++; }
  return (i === 0 ? n : n.toFixed(n < 10 ? 1 : 0)) + " " + u[i];
}
export function ago(iso) {
  if (!iso) return "";
  var s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000));
  if (s < 60) return s + " s";
  if (s < 3600) return Math.floor(s / 60) + " min";
  return Math.floor(s / 3600) + " h " + Math.floor((s % 3600) / 60) + " min";
}

export function until(iso) {
  var s = Math.ceil((new Date(iso).getTime() - Date.now()) / 1000);
  return s <= 0 ? "Trying again…" : "Next try in " + (s < 60 ? s + " s" : Math.floor(s / 60) + " min " + s % 60 + " s");
}

export function notice(text) {
  return '<p class="notice" role="alert">' + esc(text) + "</p>";
}
// alerts go on top of every page.
export function alerts() {
  var list = [];
  if (isStale()) list.push("App VPN is not responding. The status below may be out of date.");
  if (state.rulesFailed) {
    list.push(state.signedIn
      ? "The protection rules could not be applied. Apps may not be protected. App VPN keeps trying."
      : "The protection rules could not be removed. Apps may stay blocked. App VPN keeps trying.");
  }
  if (!state.signedIn && state.status.error) list.push(state.status.error);
  if (state.signedIn && state.apps.some(function (a) { return a.recovered && !a.selected; })) {
    list.push("Your app selection was lost. Select your apps again in Apps: until then, the ones that used the VPN stay protected.");
  }
  return '<div class="alerts">' + list.map(notice).join("") + "</div>";
}

export function header(title, right) {
  return '<header class="top"><h1>' + title + '</h1><div class="grow"></div>' + (right || "") + "</header>";
}
export function providerName() {
  return state.provider === "nordvpn" ? "NordVPN" : "WireGuard file";
}
export function readOnly() {
  return state.canEdit ? "" : '<p class="notice">Open App VPN from the FygoOS desktop, as an admin, to make changes.</p>';
}
export function problem() {
  var st = state.status, html = "";
  if (st.state === "error") {
    html = '<p class="notice" role="alert">' + esc(st.error) +
      (st.retryAt ? ' <span aria-live="off" data-until="' + esc(st.retryAt) + '">' + until(st.retryAt) + "</span>" : "") + "</p>";
  }
  return html + (ui.error ? notice(ui.error) : "");
}
// trying says what a connection in progress is doing.
export function trying(st) {
  if (!st.attempt) return "Waiting for " + st.server; // the tunnel was repaired
  return (st.server ? "Trying " + st.server : "Looking for a server") + ", attempt " + st.attempt;
}

