// Apps: which ones use the VPN. The words come from the server (banner.js).
import { countryNames } from "./location.js";
import { NONE, NO_APP, appChip, changeError, count, esc, header, icon, off } from "./parts.js";
import { bannerClicks, vpnBanner } from "./banner.js";

// downBanner is shown only while something is wrong. The notices under the
// header say the rest: no answer, or rules that failed.
function downBanner(state, ui) {
  const wrong = ["blocked", "connecting", "exposed", "unknown"].includes(state.protection);
  return wrong && !ui.stale && !state.rulesFailed ? vpnBanner(state, ui, { slim: true }) : "";
}

// ---------- Table ----------

// help explains the two chips that ask for something.
function help(app) {
  if (app.docker) return "";
  if (app.recovered && !app.selected) return "Your choice for this app was lost. Turn its switch on to use the VPN. To stop using it, turn the switch on, then off.";
  return app.missing ? "App VPN can't find this app now. Its protection stays in place. Turn its switch off if you uninstalled it." : "";
}

// address is what websites see, when it is certain.
function address(app, state, ui) {
  if (ui.stale || !app.selected || !app.running || app.missing) return NONE;
  if (app.protection === "protected" && state.status.publicIP) return esc(state.status.publicIP);
  return app.protection === "exposed" && state.status.state === "error" && !state.killSwitch ? "Home connection" : NONE;
}

function toggle(app, ui, described = "") {
  return `<td role="cell" class="r"><button type="button" class="switch" role="switch" aria-checked="${app.selected}" aria-label="${esc(app.title)} uses the VPN" ` +
    `data-action="app" data-name="${esc(app.name)}" data-key="app-${esc(app.name)}"${described}${off(ui)}></button></td>`;
}

function row(app, state, ui) {
  const text = help(app), id = esc("help-" + app.name);
  return `<tr role="row"><th role="rowheader" scope="row">${esc(app.title)}</th><td role="cell"${text ? ` title="${esc(text)}"` : ""}>${appChip(app, ui)}</td>` +
    `<td role="cell" class="num">${address(app, state, ui)}</td>${toggle(app, ui, text ? ` aria-describedby="${id}"` : "")}</tr>` +
    // The tooltip of the chip is for the mouse. In the default window this row is
    // for the keyboard; at the other sizes it is always there (app.css).
    (text ? `<tr role="row" class="tip"><td role="cell" colspan="4" class="muted small" id="${id}">${esc(text)}</td></tr>` : "");
}

// dockerRow has a switch only to turn off an app chosen before it used Docker.
function dockerRow(app, ui) {
  return `<tr role="row"><th role="rowheader" scope="row">${esc(app.title)}</th><td role="cell" colspan="${app.selected ? 2 : 3}">${appChip(app, ui)}</td>${app.selected ? toggle(app, ui) : ""}</tr>`;
}

// The roles are those that the tags have already: the rows are grids on a phone,
// and a browser may then forget that this is a table.
function table(state, ui) {
  const docker = state.apps.filter((a) => a.docker);
  return '<section class="card table" data-scroll="apps" data-key="apps" tabindex="0" aria-label="Apps"><table role="table"><thead role="rowgroup"><tr role="row"><th role="columnheader" scope="col" class="c-app">App</th>' +
    '<th role="columnheader" scope="col" class="c-status">Status</th><th role="columnheader" scope="col" class="c-ip">IP address</th><th role="columnheader" scope="col" class="c-use r">Use VPN</th></tr></thead>' +
    `<tbody role="rowgroup" data-region="apps">${state.apps.filter((a) => !a.docker).map((a) => row(a, state, ui)).join("")}</tbody>` +
    (docker.length ? `<tbody role="rowgroup" data-region="docker"><tr role="row"><th role="rowheader" scope="rowgroup" colspan="4" class="group">Docker apps</th></tr>${docker.map((a) => dockerRow(a, ui)).join("")}</tbody>` : "") +
    "</table></section>" +
    '<p class="muted small">The kill switch and IPv6 options are in <a class="link" href="#settings" data-key="options">Settings</a>.</p>';
}

const EMPTY = `<section class="card empty">${icon("apps", 32)}<b>${NO_APP.title}</b><p class="muted">${NO_APP.text}</p></section>`;

export const apps = {
  title: "Apps",
  init: () => ({}),
  enter: countryNames,
  render(state, ui) {
    const usable = state.apps.filter((a) => !a.docker), chosen = usable.filter((a) => a.selected).length;
    return header("Apps", `<span class="muted" data-region="used">${usable.length ? `${chosen} of ${count(usable.length, "app")} chosen` : ""}</span>`) +
      `<div class="content fit stack"><div class="alerts in" data-region="banner">${downBanner(state, ui)}</div>` +
      `<div class="alerts in" data-region="problem">${changeError(ui)}</div>${state.apps.length ? table(state, ui) : EMPTY}</div>`;
  },
  on: {
    click: {
      app(el, ctx) { ctx.change("apps", { name: el.dataset.name, on: el.getAttribute("aria-checked") !== "true" }); },
      ...bannerClicks
    }
  }
};
