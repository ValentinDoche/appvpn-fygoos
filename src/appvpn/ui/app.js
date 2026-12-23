// App VPN window: sign-in (provider, then token or file), Overview, Location,
// Apps. State comes from GET api/state every 2 s; changes are POSTs.
import { app, change, downloadDiagnostics, forget, loadError, onRender, page, refresh, state, ui, watchTheme } from "./core.js";
import { alerts, icon, notice, shield, until } from "./parts.js";
import { appsPage } from "./apps.js";
import { locationPage } from "./location.js";
import { overviewPage } from "./overview.js";
import { PROVIDERS, signIn } from "./signin.js";

function render() {
  if (!state) {
    app.innerHTML = loadError ? '<div class="main"><div class="center">' + notice(loadError) + "</div></div>" : "";
    return;
  }
  var active = document.activeElement;
  if (active && active.tagName === "INPUT" && app.contains(active) && active.type !== "file") return;
  app.innerHTML = state.signedIn ? shell() : signIn();
}

function shell() {
  var cur = page(), st = state.status, ok = st.state === "connected";
  var nav = [["overview", "Overview"], ["location", "Location"], ["apps", "Apps"]].map(function (n) {
    return '<a href="#' + n[0] + '" aria-label="' + n[1] + '" title="' + n[1] + '"' +
      (n[0] === cur ? ' aria-current="page"' : "") + ">" + icon(n[0], 20) + "</a>";
  }).join("");
  var label = { connected: "Connected", connecting: "Connecting", error: "Not connected", disconnected: "Not connected" }[st.state];
  var dot = '<span class="dot' + (ok ? "" : " bad") + '" role="img" aria-label="' + label + '" title="' + label +
    '" style="color:var(--' + (ok ? "ok" : "bad") + ')"><span></span></span>';
  var body = cur === "location" ? locationPage() : cur === "apps" ? appsPage() : overviewPage();
  return '<nav class="side" aria-label="App VPN">' + '<div class="logo">' + shield(26, "var(--accent)") + "</div>" + nav +
    '<div class="grow"></div>' + dot + '</nav><div class="main">' + alerts() + body + "</div>";
}
// ---------- Events ----------
app.addEventListener("click", function (e) {
  var el = e.target.closest("[data-action]");
  if (!el || el.disabled) return;
  var a = el.getAttribute("data-action");
  if (a === "provider") {
    ui.provider = PROVIDERS.filter(function (p) { return p.id === el.getAttribute("data-id"); })[0];
    ui.step = 2; ui.error = ""; ui.conf = ""; ui.fileName = ""; render();
    var t = document.getElementById("token");
    if (t) t.focus();
  } else if (a === "back") {
    ui.step = 1; ui.error = ""; render();
  } else if (a === "signout") {
    ui.countries = null; ui.step = 1;
    change("signout", {});
  } else if (a === "reconnect") {
    change("reconnect", {});
  } else if (a === "leaktest") {
    change("leaktest", {});
  } else if (a === "diagnostics") {
    el.disabled = true;
    downloadDiagnostics();
  } else if (a === "country") {
    ui.pickCountry = el.getAttribute("data-code"); ui.pickCity = ""; render();
  } else if (a === "city") {
    if (!ui.pickCountry) ui.pickCountry = state.country;
    ui.pickCity = el.getAttribute("data-city"); render();
  } else if (a === "connect") {
    var code = ui.pickCountry !== null ? ui.pickCountry : state.country;
    var city = ui.pickCountry !== null ? ui.pickCity : state.city;
    change("location", { country: code || "", city: city || "" }).then(function () {
      ui.pickCountry = null; location.hash = "overview";
    });
  } else if (a === "app") {
    change("apps", { name: el.getAttribute("data-name"), on: el.getAttribute("aria-checked") !== "true" });
  } else if (a === "option") {
    var body = {};
    body[el.getAttribute("data-key")] = el.getAttribute("aria-checked") !== "true";
    change("options", body);
  }
});
app.addEventListener("change", function (e) {
  if (e.target.getAttribute("data-action") !== "file" || !e.target.files[0]) return;
  var file = e.target.files[0];
  if (file.size > 32768) { ui.error = "This file is too large for a WireGuard configuration."; render(); return; }
  file.text().then(function (text) { ui.conf = text; ui.fileName = file.name; ui.error = ""; render(); });
});
app.addEventListener("input", function (e) {
  if (e.target.id === "token") { ui.token = e.target.value; return; }
  if (e.target.getAttribute("data-action") !== "search") return;
  ui.search = e.target.value;
  var pos = e.target.selectionStart;
  e.target.blur(); render();
  var s = app.querySelector('[data-action="search"]');
  if (s) { s.focus(); s.setSelectionRange(pos, pos); }
});
app.addEventListener("submit", function (e) {
  e.preventDefault();
  var p = ui.provider, body = { provider: p.id };
  if (p.id === "wireguard") {
    if (!ui.conf) { ui.error = "Choose a WireGuard file."; render(); return; }
    body.conf = ui.conf;
  } else {
    body.token = (document.getElementById("token") || {}).value || "";
    if (!body.token.trim()) { ui.error = "Paste your access token."; render(); return; }
  }
  document.activeElement.blur();
  change("signin", body).then(function () {
    if (state && state.signedIn) { ui.step = 1; ui.conf = ""; ui.token = ""; location.hash = "overview"; }
  });
});
window.addEventListener("hashchange", render);

onRender(render);
watchTheme();
refresh();
setInterval(refresh, 2000);
setInterval(function () { // the countdown alone: a full render each second would lose the focus
  var el = app.querySelector("[data-until]");
  if (el) el.textContent = until(el.getAttribute("data-until"));
}, 1000);
// Durations ("Connected for") change without a state change.
setInterval(function () { if (state && state.signedIn) { forget(); } }, 30000);
