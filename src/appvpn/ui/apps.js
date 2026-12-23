// Apps: which ones use the VPN. The words come from the server (parts.js).
import { NONE, appChip, banner, changeError, count, countdown, esc, header, icon, isFile, place, status } from "./parts.js";

// ---------- Banner ----------

// about ends a sentence with the chosen apps that run, those to choose again
// included: "2 apps have no internet access".
function about(state, one, many) {
  const n = state.apps.filter((a) => a.running && (a.selected || a.recovered)).length;
  return n ? `${count(n, "app")} ${n === 1 ? one : many}` : "None of your chosen apps is running.";
}

function leakText(leak) {
  const found = "The leak test found that ";
  if (leak?.homeIP) return `${found}${leak.app} shows your home IP address.`;
  if (leak?.dnsLeak) return `${found}the DNS requests of ${leak.app} use your home connection.`;
  if (leak?.ipv6) return `${found}${leak.app} can use IPv6 outside the VPN.`;
  return "The last leak test found a leak. Run the test again.";
}

// target is where the VPN connects to, "" when only the country code is known.
function target(state, ui) {
  if (state.status.country) return place(state.status);
  const country = ui.location.countries?.find((c) => c.code === state.country);
  return country ? place({ country: country.name, city: state.city }) : "";
}

const RECONNECT = ["reconnect", "Reconnect"];

// trouble is why the VPN is down, with the button that helps: an action, or a page.
function trouble(state, ui) {
  const { code, error } = state.status, where = target(state, ui);
  if (code === "bad_credentials") return [error, ["#settings", "Update token"]];
  if (code === "no_server" && state.country) {
    return [where ? `No server is available in ${where}. Choose another location.` : error, ["#location", "Change location"]];
  }
  if (["invalid_file", "file_too_large", "file_no_endpoint", "file_many_peers"].includes(code)) return [error, ["#settings", "Replace file"]];
  return [!error || code === "no_handshake" && !isFile(state) ? "" : error, RECONNECT];
}

// say is [text, button] while the apps are blocked or exposed (design/COPY.md, 3.3).
function say(state, ui) {
  const st = state.status, connecting = st.state === "connecting";
  if (state.protection === "exposed") {
    if (st.state === "connected" || state.killSwitch) return [leakText(state.leak)]; // only a leak exposes them then
    const button = ["killon", "Turn on the kill switch"];
    if (connecting) return ["The VPN is connecting and the kill switch is off. " + about(state, "may use your home connection.", "may use your home connection."), button];
    return [(trouble(state, ui)[0] || "The VPN is down and the kill switch is off.") + " " + about(state, "uses your home connection.", "use your home connection."), button];
  }
  const cut = (end) => about(state, "has no internet access " + end, "have no internet access " + end);
  if (connecting) {
    const where = target(state, ui);
    return [(st.reconnecting ? "Reconnecting. " : isFile(state) ? "Connecting with your WireGuard file. " : where ? `Connecting to ${where}. ` : "Connecting. ") +
      cut("until the VPN is connected.")];
  }
  const [text, button] = trouble(state, ui);
  return [text || "The VPN is down. " + cut("until it is back."), button];
}

// downBanner is shown only while something is wrong. When the status is not
// known, the notice under the header says it.
function downBanner(state, ui) {
  if (ui.stale || !["blocked", "connecting", "exposed"].includes(state.protection)) return "";
  const [text, button] = say(state, ui), look = status(state, ui);
  const tone = look.tone === "bad" ? "" : " primary";
  const action = !button ? "" : button[0].startsWith("#") ? `<a class="btn${tone}" href="${button[0]}" data-key="banner">${button[1]}</a>`
    : `<button type="button" class="btn${tone}" data-action="${button[0]}" data-key="banner"${ui.busy ? " disabled" : ""}>${button[1]}</button>`;
  return banner({ status: look, text, action, slim: true, spinning: state.protection === "connecting", next: state.status.retryAt ? countdown(state.status.retryAt) : "" });
}

// ---------- Table ----------

// help explains the two chips that ask for something.
function help(app) {
  if (app.docker) return "";
  if (app.recovered && !app.selected) return "This app is still protected, but your choice was lost. Turn its switch on or off.";
  return app.missing ? "App VPN can't find this app now. Its protection stays in place. Turn its switch off if you uninstalled it." : "";
}

// address is what websites see, when it is certain.
function address(app, state, ui) {
  if (ui.stale || !app.selected || !app.running || app.missing) return NONE;
  if (app.protection === "protected" && state.status.publicIP) return esc(state.status.publicIP);
  return app.protection === "exposed" && state.status.state === "error" && !state.killSwitch ? "Home connection" : NONE;
}

function toggle(app, ui, described = "") {
  return `<td class="r"><button type="button" class="switch" role="switch" aria-checked="${app.selected}" aria-label="${esc(app.title)} uses the VPN" ` +
    `data-action="app" data-name="${esc(app.name)}" data-key="app-${esc(app.name)}"${described}${ui.busy ? " disabled" : ""}></button></td>`;
}

function row(app, state, ui) {
  const text = help(app), id = esc("help-" + app.name);
  return `<tr><th scope="row">${esc(app.title)}</th><td${text ? ` title="${esc(text)}"` : ""}>${appChip(app, ui)}</td>` +
    `<td class="num">${address(app, state, ui)}</td>${toggle(app, ui, text ? ` aria-describedby="${id}"` : "")}</tr>` +
    // The tooltip of the chip is for the mouse: this row is for the keyboard.
    (text ? `<tr class="tip"><td colspan="4" class="muted small" id="${id}">${esc(text)}</td></tr>` : "");
}

// dockerRow has a switch only to turn off an app chosen before it used Docker.
function dockerRow(app, ui) {
  return `<tr><th scope="row">${esc(app.title)}</th><td colspan="${app.selected ? 2 : 3}">${appChip(app, ui)}</td>${app.selected ? toggle(app, ui) : ""}</tr>`;
}

function table(state, ui) {
  const docker = state.apps.filter((a) => a.docker);
  return '<section class="card table" data-scroll="apps" data-key="apps" tabindex="0" aria-label="Apps"><table><thead><tr><th scope="col" class="c-app">App</th>' +
    '<th scope="col" class="c-status">Status</th><th scope="col" class="c-ip">IP address</th><th scope="col" class="c-use r">Use VPN</th></tr></thead>' +
    `<tbody data-region="apps">${state.apps.filter((a) => !a.docker).map((a) => row(a, state, ui)).join("")}</tbody>` +
    (docker.length ? `<tbody data-region="docker"><tr><th scope="rowgroup" colspan="4" class="group">Docker apps</th></tr>${docker.map((a) => dockerRow(a, ui)).join("")}</tbody>` : "") +
    "</table></section>" +
    '<p class="muted small">The kill switch and IPv6 options are in <a class="link" href="#settings" data-key="options">Settings</a>.</p>';
}

const EMPTY = `<section class="card empty">${icon("apps", 32)}<b>No app can use the VPN yet</b>` +
  "<p class=\"muted\">Apps with full access to the NAS can't use it. Install another app from the App Center and it will appear here.</p></section>";

export const apps = {
  title: "Apps",
  init: () => ({}),
  render(state, ui) {
    const usable = state.apps.filter((a) => !a.docker), chosen = usable.filter((a) => a.selected).length;
    return header("Apps", `<span class="muted" data-region="used">${usable.length ? `${chosen} of ${count(usable.length, "app")} chosen` : ""}</span>`) +
      `<div class="content fit stack"><div class="alerts in" data-region="banner">${downBanner(state, ui)}</div>` +
      `<div class="alerts in" data-region="problem">${changeError(ui)}</div>${state.apps.length ? table(state, ui) : EMPTY}</div>`;
  },
  on: {
    click: {
      app(el, ctx) { ctx.change("apps", { name: el.dataset.name, on: el.getAttribute("aria-checked") !== "true" }); },
      killon(el, ctx) { ctx.change("options", { killSwitch: true }); },
      reconnect(el, ctx) { ctx.change("reconnect"); }
    }
  }
};
