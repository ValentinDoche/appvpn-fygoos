// The status and the banner of the VPN, on Overview and Apps (design/COPY.md,
// 3.3). Pure, as parts.js.

import { count, countdown, esc, icon, off, place, retryButton, time } from "./parts.js";
import { FILE_ERRORS, badSecret, fileWord, isFile, signKind, signWords } from "./providers.js";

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

// banner. status: from status(). text is escaped. next: a countdown(), not read
// by screen readers. action: HTML of one button (.primary, except on red).
// spinning: a connection is in progress. slim: one line.
export function banner({ status: s, text = "", next = "", action = "", spinning = false, slim = false }) {
  const tone = s.tone === "bad" ? "alarm" : s.tone;
  return `<section class="banner${tone ? " " + tone : ""}${slim ? " slim" : ""}"><span class="sign">${icon(spinning ? "spinner" : s.icon, slim ? 16 : 22)}</span>` +
    `<p class="say"><span data-live="polite"><b>${esc(s.title)}</b>${text ? ` <span>${esc(text)}</span>` : ""}</span>${next ? ` <span class="next">${next}</span>` : ""}</p>${action}</section>`;
}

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
// vpnBanner is the status and what to do about it. slim: for Apps.
export function vpnBanner(state, ui, { slim = false } = {}) {
  const s = status(state, ui), { retryAt } = state.status;
  if (ui.stale) return banner({ status: s, slim, text: stale.text, next: stale.updated(ui), action: retryButton });
  return banner({ status: s, slim, ...say(state, ui, slim), spinning: state.status.state === "connecting" && s.tone === "warn", next: retryAt ? countdown(retryAt) : "" });
}
