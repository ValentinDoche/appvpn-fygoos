// The window around the pages, and what replaces them before the first state,
// for a user who is not an admin, and when App VPN does not answer. Pure.

import { brand, esc, header, icon, notice, retryButton } from "./parts.js";
import { banner, stale, status } from "./banner.js";
import { apps } from "./apps.js";
import { location } from "./location.js";
import { overview } from "./overview.js";
import { settings } from "./settings.js";
import { signin } from "./signin.js";

// PAGES, those with a link in the sidebar first.
export const PAGES = { overview, location, apps, settings, signin };
const LINKS = ["overview", "location", "apps", "settings"];

// pageID is the page to show, null before the first state.
export function pageID(state, hash) {
  if (!state) return null;
  if (!state.signedIn) return "signin";
  const id = hash.replace("#", "");
  return LINKS.includes(id) ? id : "overview";
}

// visit changes when the page opens: also when the provider does, since what a
// page has loaded is about the one before.
export function visit(state, id) { return id && id + " " + state.provider; }

// frameHTML is the window without its page, which goes in #main.
export function frameHTML(state, ui, id) {
  // Focused when the control that had the focus is gone.
  const main = '<div class="main" id="main" tabindex="-1"></div>';
  if (id === "signin" || ui.forbidden || ui.loadFailed) return main;
  const links = LINKS.map((l) => `<a href="#${l}" data-key="nav-${l}" aria-label="${PAGES[l].title}" title="${PAGES[l].title}"` +
    `${l === id ? ' aria-current="page"' : ""}>${icon(l, 20)}</a>`).join("");
  const s = status(state, ui);
  return `<div class="side"><div class="logo">${icon("shield", 26)}</div><nav class="links" aria-label="App VPN" data-region="links">${links}</nav>` +
    `<div class="grow"></div><span class="dot ${s.tone}" data-region="dot" role="img" aria-label="${s.title}" title="${s.title}"><span></span></span></div>${main}`;
}

// mainHTML is what goes in #main.
export function mainHTML(state, ui, id) {
  if (ui.forbidden) return message("lock", "Open App VPN from the FygoOS desktop, as an admin.");
  if (ui.loadFailed) {
    return message("warning", "App VPN is not responding", "Check that it is running in the App Center, then try again.", retryButton);
  }
  if (!state) return loading();
  const alerts = `<div class="alerts" data-region="alerts">${notices(state, ui, id)}</div>`;
  return PAGES[id].render(state, ui).replace("</header>", (end) => end + alerts);
}

function message(iconName, title, text = "", action = "") {
  return `${brand()}<div class="center"><div class="empty">${icon(iconName, 32)}<h1 data-live="assertive">${esc(title)}</h1>` +
    `${text ? `<p data-live="assertive">${esc(text)}</p>` : ""}${action}</div></div>`;
}

function loading() {
  const card = (...lines) => `<section class="card" aria-hidden="true">${lines.map((l) => `<span class="skel ${l}"></span>`).join("")}</section>`;
  return header("Overview", '<button type="button" class="btn" data-key="reconnect" disabled>Reconnect</button>') + `<div class="content fit">${banner({ status: status(null) })}<div class="grid2">` +
    card("w1", "w2 tall", "w3", "w3", "w2") + card("w1", "w2 tall", "fill") + card("w1", "w3", "w2", "w3", "w2") + card("w1", "w2 tall", "w3", "w3", "w2") +
    "</div></div>";
}

// notices go under the header of every page.
function notices(state, ui, id) {
  const list = [], own = PAGES[id].ownStatus;
  if (ui.stale && !own) {
    list.push(notice(stale.text, { tone: "info", more: stale.updated(ui), action: retryButton }));
  }
  if (state.rulesFailed && (!own || !state.signedIn)) {
    list.push(notice(state.signedIn
      ? "The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center."
      : "You are signed out, but some apps may stay blocked. App VPN keeps trying to unblock them."));
  } else if (!state.signedIn && state.status.error) {
    list.push(notice(state.status.error));
  }
  if (state.signedIn && state.apps.some((a) => a.recovered && !a.selected)) {
    list.push(notice("Your choice of apps was lost. Choose your apps again. Until then, the ones that used the VPN keep the same protection.",
      { tone: "warn", action: id === "apps" ? "" : '<a class="btn" href="#apps" data-key="lost-apps">Choose apps</a>' }));
  }
  return list.join("");
}
