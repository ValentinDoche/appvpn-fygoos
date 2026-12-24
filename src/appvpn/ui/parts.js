// Pieces shared by the pages. Everything here is pure: values in, HTML out.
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

// ---------- Providers ----------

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

// providerName is the name to show. Without one, the id: the server does the same
// for a provider it does not know.
export function providerName(state) { return state.providerName || state.provider || ""; }

const own = (table, id, other = "") => Object.hasOwn(table, id) ? table[id] : other;

// The help of each provider, by its id: where to find what it gives, only as its
// own site says it. "" for a provider without one.
const TOKEN_HELP = { nordvpn: "Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token." };
const KEY_HELP = {
  surfshark: "Where to create it: your Surfshark account › VPN › Manual setup › Desktop or mobile › WireGuard › I don't have a key pair. " +
    "Surfshark shows it only once. Paste the private key, not the public one."
};
const USERNAME_HELP = {
  pia: "It looks like p1234567, not your email address. Where to find it: the welcome email from Private Internet Access.",
  expressvpn: "Not the ones of your ExpressVPN account. They are on the same page as the file.",
  cyberghost: "Enter the username and password that CyberGhost gives for this file.",
  openvpn: "Only if your VPN provider gave you a username and password for this file."
};
export function usernameHelp(id) { return own(USERNAME_HELP, id); }

// A file of any provider has a help.
const FILE_HELP = {
  protonvpn: "Where to create it: account.protonvpn.com › Downloads › WireGuard configuration. It stays on your NAS.",
  ipvanish: "IPVanish gives you this file. It stays on your NAS.",
  expressvpn: "Where to find it: the setup page of ExpressVPN › Advanced setup › Manual configuration. Each file is for one location. It stays on your NAS.",
  cyberghost: "CyberGhost gives you this file. If the download is a ZIP file, extract it first, then add all its files together. They stay on your NAS.",
  openvpn: "Your VPN provider gives you this file. If other files came with it, add them all together. They stay on your NAS."
};
export function fileHelp(id) { return own(FILE_HELP, id, "Your VPN provider gives you this file. It stays on your NAS."); }

// FILES are the kinds of sign-in with a file. word: what it is called. large:
// when it has more than max bytes, as in Go. body: how it is sent. others: how
// many files may come with it, the certificates and keys that it names.
export const FILES = {
  file: { word: "WireGuard file", type: ".conf", accept: ".conf,text/plain", others: 0, empty: "Choose a WireGuard file.",
    max: 32 << 10, large: "This file is too large for a WireGuard file. Choose another one.", body: (conf, confName) => ({ conf, confName }) },
  file_login: { word: "OpenVPN file", type: ".ovpn", accept: ".ovpn,.crt,.cer,.pem,.key", others: 4, empty: "Choose an OpenVPN file.",
    max: 64 << 10, large: "This file is too large for an OpenVPN file. Choose another one.", body: (file, fileName, extra) => ({ file, fileName, ...extra.length && { extra } }) }
};

// SECRETS are the kinds of sign-in with one secret field, by the name of the
// field in the request, which is the kind itself.
export const SECRETS = {
  token: { label: "Access token", again: "New access token", empty: "Paste your access token.", help: (id) => own(TOKEN_HELP, id) },
  key: { label: "Private key", again: "New private key", empty: "Paste your private key.", help: (id) => own(KEY_HELP, id) }
};

// readSecret is what to send, or what is missing.
export function readSecret(kind, typed) {
  const value = typed.trim();
  return value ? { body: { [kind]: value } } : { error: SECRETS[kind].empty };
}

// FILE_ERRORS are the codes about the file itself: only another file helps.
export const FILE_ERRORS = ["invalid_file", "file_too_large", "file_no_endpoint", "file_many_peers"];

// badSecret: the error is about what the user signed in with, or typed.
export function badSecret(code) { return code === "bad_credentials" || code === "invalid_key"; }

// The words that depend on what the user signed in with (account.sign). A file
// alone has its own, see isFile.
const SIGN_WORDS = {
  token: {
    saved: ({ tokenEnd }) => tokenEnd ? "Token ending in " + tokenEnd : "Token saved",
    update: "Update token", deleted: "Your token is deleted from the NAS",
    kept: "Your current token is still in use.", checking: "Checking the new token"
  },
  key: {
    // Never "accepted" nor "revoked": the provider is not asked about a key.
    saved: () => "Signed in with a private key",
    update: "Update key", deleted: "Your private key is deleted from the NAS",
    kept: "Your current key is still in use.", checking: "Checking the new key"
  },
  login: {
    // 0.5.0 drops both when it saves the settings: none after going back to it.
    saved: ({ username }) => username ? "Signed in as " + username : "Username and password missing",
    update: "Update password", deleted: "Your username and password are deleted from the NAS",
    kept: "Your current password is still in use.", checking: "Checking your username and password"
  },
  file_login: {
    // Never "Signed in as": nothing is asked to the provider when it is saved.
    // A file of the "OpenVPN file" choice may need none.
    saved: ({ username }, brand) => username ? "Username: " + username : brand ? "Username and password missing" : "",
    update: "Update password", deleted: "Your file, username and password are deleted from the NAS",
    kept: "Your current password is still in use.", checking: "Checking your username and password"
  }
};

// signKind is guessed for a state of 0.5.0, which has no account.sign.
export function signKind(state) { return state.account?.sign || (state.provider === "wireguard" ? "file" : "token"); }

// isFile: a WireGuard or an OpenVPN file, whatever the provider. isBrand: the
// file of a provider that has a name, not of the choices of a file.
export function isFile(state) { return Object.hasOwn(FILES, signKind(state)); }
export function isBrand(state) { return isFile(state) && !isPlainFile(state.provider); }
export function isPlainFile(id) { return id === "wireguard" || id === "openvpn"; }

// hasLogin: signed in with a username and a password, with a file or not.
export function hasLogin(state) { return ["login", "file_login"].includes(signKind(state)); }

// fileWord is "WireGuard file" or "OpenVPN file", for a state that isFile.
export function fileWord(state) { return FILES[signKind(state)].word; }

// protocol is a name to show. A server before OpenVPN does not send it.
export function protocol(state) { return state.status.protocol || "WireGuard"; }

// signWords is undefined for a file alone, and for a kind that this window has
// no form for: nothing can be updated then.
export function signWords(state) {
  const kind = signKind(state);
  return Object.hasOwn(SIGN_WORDS, kind) ? SIGN_WORDS[kind] : undefined;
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

// ---------- Status ----------

// The protection word comes from the server, never from here (design/COPY.md, 2).
const STATUS = {
  protected: { tone: "ok", icon: "shield", title: "Protected" },
  blocked: { tone: "warn", icon: "lock", title: "Apps blocked" },
  exposed: { tone: "bad", icon: "warning", title: "Apps exposed" },
  none: { tone: "", icon: "apps", title: "No app uses the VPN" },
  unknown: { tone: "", icon: "question", title: "Status unknown" },
  loading: { tone: "", icon: "spinner", title: "Loading" }
};
STATUS.connecting = STATUS.blocked; // sent only with the kill switch on

// status is what the dot, the banner and the chips say: { tone, icon, title }.
export function status(state, ui) {
  if (!state) return STATUS.loading;
  return !ui.stale && Object.hasOwn(STATUS, state.protection) ? STATUS[state.protection] : STATUS.unknown;
}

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

// banner. status: from status(). text is escaped. next: a countdown(), not read
// by screen readers. action: HTML of one button (.primary, except on red).
// spinning: a connection is in progress. slim: one line.
export function banner({ status: s, text = "", next = "", action = "", spinning = false, slim = false }) {
  const tone = s.tone === "bad" ? "alarm" : s.tone;
  return `<section class="banner${tone ? " " + tone : ""}${slim ? " slim" : ""}"><span class="sign">${icon(spinning ? "spinner" : s.icon, slim ? 16 : 22)}</span>` +
    `<p class="say"><span data-live="polite"><b>${esc(s.title)}</b>${text ? ` <span>${esc(text)}</span>` : ""}</span>${next ? ` <span class="next">${next}</span>` : ""}</p>${action}</section>`;
}

// ---------- Banner of the VPN, on Overview and Apps (design/COPY.md, 3.3) ----------

// off is for the controls that send a change.
export function off(ui) { return ui.busy || ui.stale ? " disabled" : ""; }

function bannerButton(action, label, ui, tone = " primary") {
  return `<button type="button" class="btn${tone}" data-action="${action}" data-key="${action}"${off(ui)}>${label}</button>`;
}

// The key is not the one of the same link in a card.
function bannerLink(page, label) { return `<a class="btn primary" href="#${page}" data-key="banner-${page}">${label}</a>`; }

// bannerClicks are the actions of these buttons, for the "on.click" of a page.
export const bannerClicks = {
  reconnect(el, ctx) { ctx.change("reconnect"); },
  killon(el, ctx) { ctx.change("options", { killSwitch: true }); }
};

// chosenPlace is "France, Paris" before the VPN is connected. The state has only
// the code of the chosen country: "" when its name is not known.
export function chosenPlace(state, ui) {
  if (state.status.country) return place(state.status);
  const country = (ui.location.countries || []).find((c) => c.code === state.country);
  return country ? place({ country: country.name, city: state.city }) : "";
}

// about ends a sentence with the chosen apps that run, those to choose again
// included: one or many of them, or none.
function about(state, one, many, none) {
  const n = state.apps.filter((a) => a.running && (a.selected || a.recovered)).length;
  return n ? count(n, "app") + " " + (n === 1 ? one : many) : none;
}
const NO_ACCESS = "Your chosen apps will have no internet access if they start now.";
const AT_HOME = "Your chosen apps will use your home connection if they start now.";

function leakFound({ status: { state }, leak, ipv6Blocked }) {
  const found = "The leak test found that ";
  if (leak && !leak.error) {
    if (leak.homeIP) return `${found}${leak.app} shows your home IP address.`;
    if (leak.dnsLeak) return `${found}the DNS requests of ${leak.app} use your home connection.`;
    if (leak.ipv6 && ipv6Blocked) return `${found}${leak.app} can use IPv6 outside the VPN.`;
  }
  return "The last leak test found a leak. " + (state === "connected" ? "Run the test again." : "You can test again when the VPN is back.");
}

// whyDown is the sentence and what the user can do. usual: the VPN is down
// without more to say.
function whyDown(state, ui) {
  const { code, error } = state.status, where = chosenPlace(state, ui);
  const words = signWords(state), update = words ? bannerLink("settings", words.update) : "";
  if (badSecret(code)) return { text: error, action: update };
  // A server does not answer a key that its provider no longer knows.
  if (code === "no_handshake" && signKind(state) === "key") return { text: error, action: update };
  if (code === "no_server" && state.country) {
    return { text: where ? `No server is available in ${where}. Choose another location.` : error, action: bannerLink("location", "Change location") };
  }
  if (FILE_ERRORS.includes(code)) {
    return { text: error, action: bannerLink("settings", "Replace file") };
  }
  return { text: error || "", usual: !error || code === "no_handshake" && !isFile(state), action: bannerButton("reconnect", "Reconnect", ui) };
}

// say is the sentence and the button, for the word of the server.
function say(state, ui, slim) {
  const st = state.status, on = st.state === "connected", connecting = st.state === "connecting";
  if (state.rulesFailed) {
    return { text: "The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center." };
  }
  if (state.protection === "unknown") {
    return { text: "App VPN can't protect your chosen apps now. Check that they are still installed.", action: slim ? "" : bannerLink("apps", "Choose apps") };
  }
  const why = on || connecting ? null : whyDown(state, ui);
  if (state.protection === "none") {
    return why && why.text ? why : { text: "Choose the apps that should use it.", action: bannerLink("apps", "Choose apps") };
  }
  if (state.protection === "exposed") {
    if (on || state.killSwitch) return { text: leakFound(state) }; // only a leak exposes them then
    // The kill switch comes first: it protects now, then the banner has the other button.
    const action = bannerButton("killon", "Turn on the kill switch", ui, "");
    if (connecting) {
      return { text: "The VPN is connecting and the kill switch is off. " + about(state, "may use your home connection.", "may use your home connection.", AT_HOME), action };
    }
    return { text: (why.usual ? "The VPN is down and the kill switch is off." : why.text) + " " +
      about(state, "uses your home connection.", "use your home connection.", AT_HOME), action };
  }
  if (on) {
    const where = isFile(state) || !place(st) ? "." : ` in ${place(st)}.`;
    return { text: about(state, "uses the VPN" + where, "use the VPN" + where, "None of your chosen apps is running.") };
  }
  const cut = (end) => about(state, "has no internet access " + end, "have no internet access " + end, NO_ACCESS);
  if (connecting) {
    const where = chosenPlace(state, ui);
    const doing = st.reconnecting ? "Reconnecting." : isFile(state) ? `Connecting with your ${fileWord(state)}.` : where ? `Connecting to ${where}.` : "Connecting.";
    return { text: doing + " " + cut("until the VPN is connected.") };
  }
  return why.usual ? { text: "The VPN is down. " + cut("until it is back."), action: why.action } : why;
}

// stale is said beside retryButton when App VPN does not answer. updated: HTML.
export const stale = {
  text: "App VPN is not responding.",
  updated: (ui) => `The information below is from ${time("age", ui.updatedAt)}.`
};
// retryButton: app.js handles it, on every page.
export const retryButton = '<button type="button" class="btn primary" data-action="retry" data-key="retry">Try again</button>';

// vpnBanner is the status and what to do about it. slim: for Apps.
export function vpnBanner(state, ui, { slim = false } = {}) {
  const s = status(state, ui), { retryAt } = state.status;
  if (ui.stale) return banner({ status: s, slim, text: stale.text, next: stale.updated(ui), action: retryButton });
  return banner({ status: s, slim, ...say(state, ui, slim), spinning: state.status.state === "connecting" && s.tone === "warn", next: retryAt ? countdown(retryAt) : "" });
}

// ---------- Notices, headers, controls ----------

// NO_APP is said when the list of apps is empty.
export const NO_APP = { title: "No app can use the VPN yet",
  text: "Apps with full access to the NAS can't use it. Install another app from the App Center and it will appear here." };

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
const time = (name, t) => `<span class="num" data-${name}="${esc(t)}" data-quiet></span>`;
export function since(t) { return time("since", t); }
export function agoTime(t) { return time("ago", t); }
export function countdown(t) { return time("until", t); }

// place is "France, Paris", "" when not known.
export function place({ country, city } = {}) { return [country, city].filter(Boolean).join(", "); }
