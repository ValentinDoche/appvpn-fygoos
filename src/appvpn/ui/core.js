// What every page shares: requests, the state (GET api/state every 2 s), the
// theme and the current page.

export var app = document.getElementById("app");
export let state = null;
let lastJSON = "", render = function () {};
export let failures = 0, loadError = ""; // polls failed in a row, why there is no state yet
export var ui = { step: 1, provider: null, token: "", conf: "", fileName: "", error: "", busy: false,
           countries: null, countriesError: "", search: "", pickCountry: null, pickCity: "" };

// onRender sets what redraws the window.
export function onRender(fn) { render = fn; }

// forget redraws at the next poll even if the state is the same: durations change.
export function forget() { lastJSON = ""; }

// Theme: follow FygoOS (same origin through the gateway), else the browser.
export function applyTheme() {
  var dark = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
  try {
    if (window.parent !== window) dark = window.parent.document.body.getAttribute("theme-mode") === "dark";
  } catch (e) { /* not in a FygoOS window */ }
  document.documentElement.classList.toggle("dark", dark);
}
export function watchTheme() {
  applyTheme();
  try {
    if (window.parent !== window) {
      new MutationObserver(applyTheme).observe(window.parent.document.body, { attributes: true, attributeFilter: ["theme-mode"] });
      return;
    }
  } catch (e) { /* not in a FygoOS window */ }
  if (window.matchMedia) window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", applyTheme);
}

export function request(path, body) {
  var opts = body === undefined ? { cache: "no-store" } : {
    method: "POST", cache: "no-store",
    headers: { "Content-Type": "application/json", "X-Requested-With": "appvpn" },
    body: JSON.stringify(body)
  };
  return fetch("api/" + path, opts).then(function (r) {
    return r.ok ? r : r.json().catch(function () { return {}; }).then(function (data) {
      var err = new Error(data.error || "Request failed.");
      err.fromServer = !!data.error;
      throw err;
    });
  });
}
export function api(path, body) {
  return request(path, body).then(function (r) { return r.json(); });
}

export function refresh() {
  return api("state").then(function (s) {
    var json = JSON.stringify(s), stale = isStale();
    failures = 0;
    if (json === lastJSON && !stale) return;
    if (state && state.rulesFailed && !s.rulesFailed) ui.error = ""; // it was about these rules
    lastJSON = json;
    state = s;
    render();
  }, function (e) { // keep the last state
    failures++;
    if (!state) loadError = e.fromServer ? e.message : "App VPN is not responding.";
    if (!state || failures === STALE_AFTER) render();
  });
}
var STALE_AFTER = 3;
export function isStale() { return failures >= STALE_AFTER; }

// change POSTs an action and shows the new state, or the error.
export function change(path, body) {
  ui.busy = true; ui.error = ""; render();
  return api(path, body).then(function (s) {
    ui.busy = false; failures = 0; state = s; lastJSON = JSON.stringify(s); render();
  }).catch(function (e) {
    ui.busy = false; ui.error = e.message; render();
    return refresh(); // the change may be saved all the same
  });
}

export function downloadDiagnostics() {
  ui.error = "";
  return request("diagnostics", {}).then(function (r) { return r.blob(); }).then(function (blob) {
    var link = document.createElement("a"), url = URL.createObjectURL(blob);
    link.href = url; link.download = "appvpn-diagnostics.txt";
    link.click();
    setTimeout(function () { URL.revokeObjectURL(url); }, 10000);
  }).catch(function () {
    ui.error = "The diagnostics could not be downloaded.";
  }).then(render);
}

export function page() {
  var h = location.hash.replace("#", "");
  return h === "location" || h === "apps" ? h : "overview";
}

export function loadCountries() {
  if (ui.loading) return;
  ui.loading = true;
  api("countries").then(function (list) { ui.countries = list; })
    .catch(function (e) { ui.countriesError = e.message; })
    .then(function () { ui.loading = false; render(); });
}
