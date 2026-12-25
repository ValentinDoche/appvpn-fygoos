// The Apps page: every state of design/apps.html, with the texts of
// design/COPY.md, and what its controls send.
import assert from "node:assert/strict";
import { test } from "node:test";

import { apps } from "../../src/appvpn/ui/apps.js";
import { location } from "../../src/appvpn/ui/location.js";
import { readState, stateNames } from "./states.mjs";

const newUI = (change = {}) => ({ busy: false, stale: false, error: "", location: location.init(), apps: apps.init(), ...change });
const text = (html) => html.replace(/<[^>]*>/g, " ").replace(/\s+/g, " ");
const view = (state, ui = newUI()) => apps.render(state, ui);
const words = (html) => text(html.match(/<p class="say">.*?<\/p>/)?.[0] || "").replaceAll("&#39;", "'").trim();
const button = (html) => html.match(/<section class="banner.*?<\/section>/)?.[0].match(/class="btn[^>]*>([^<]*)/)?.[1];
const rowOf = (html, title) => html.match(new RegExp(`<tr role="row"><th role="rowheader" scope="row">${title}</th>.*?</tr>`))[0];

const app = (title, change) => ({ name: title.toLowerCase(), title, running: true, docker: false, selected: true, protection: "protected", ...change });
// down has the VPN off, with one chosen app that runs.
const down = (status, change = {}) => ({ ...readState("blocked"), status: { state: "error", ...status }, apps: [app("Radarr", { protection: "blocked" })], ...change });

test("connected, the table has no banner and says what each app shows", () => {
  const html = view(readState("connected"));
  assert.equal(words(html), "");
  assert.match(text(html), /App Status IP address Use VPN/);
  assert.match(text(rowOf(html, "qBittorrent")), /qBittorrent Protected [\d.]+ $/);
  assert.match(text(rowOf(html, "Jellyfin")), /Not using VPN - Not available/);
  assert.match(text(html), /The kill switch and IPv6 options are in Settings \./);
});

test("the options and the diagnostics are not here any more", () => {
  for (const name of stateNames) {
    const state = readState(name);
    if (state.signedIn) assert.doesNotMatch(view(state), /Runs as|Block IPv6|diagnostics|full access to the NAS can't use the VPN/i, name);
  }
});

test("the header counts the chosen apps, stopped ones too, without Docker", () => {
  assert.match(view(readState("blocked")), />3 of 4 apps chosen</);
});

test("blocked: the banner, the chips and no address", () => {
  const html = view(readState("blocked"));
  assert.match(words(html), /^Apps blocked The VPN is down\. 2 apps have no internet access until it is back\.$/);
  assert.match(html, /class="banner warn slim"/);
  assert.equal(button(html), "Reconnect");
  assert.match(html, /class="next"><span class="num" data-until=/);
  assert.match(text(rowOf(html, "qBittorrent")), /Blocked - Not available/);
  assert.match(text(rowOf(html, "Sonarr")), /Stopped - Not available/);
});

test("exposed: the banner turns on the kill switch", () => {
  const html = view(readState("exposed"));
  assert.match(words(html), /^Apps exposed The request to NordVPN failed\. Check the internet connection of your NAS\. 2 apps use your home connection\.$/);
  assert.equal(button(html), "Turn on the kill switch");
  assert.match(text(rowOf(html, "qBittorrent")), /Exposed Home connection/);
  const silent = down({ code: "no_handshake", error: "Not shown." }, { killSwitch: false, protection: "exposed" });
  assert.equal(words(view(silent)), "Apps exposed The VPN is down and the kill switch is off. 1 app uses your home connection.");
});

test("connecting says where, and never what is not known", () => {
  assert.equal(words(view(readState("connecting"))), "Apps blocked Connecting to France, Paris. 2 apps have no internet access until the VPN is connected.");
  assert.equal(words(view(readState("reconnecting"))), "Apps blocked Reconnecting. 2 apps have no internet access until the VPN is connected.");
  const start = down({ state: "connecting" }, { protection: "connecting" });
  assert.equal(words(view(start)), "Apps blocked Connecting. 1 app has no internet access until the VPN is connected.");
  assert.match(words(view({ ...start, provider: "wireguard", account: { sign: "file" } })), /Connecting with your WireGuard file\./);
  const open = view({ ...start, killSwitch: false, protection: "exposed", apps: [app("Radarr", { protection: "exposed" })] });
  assert.equal(words(open), "Apps exposed The VPN is connecting and the kill switch is off. 1 app may use your home connection.");
  assert.doesNotMatch(open, />Home connection</);
});

test("a refused token and a location without server lead to the right page", () => {
  let html = view(readState("bad-token"));
  assert.match(words(html), /^Apps blocked NordVPN refused your token\. Update it to connect again\.$/);
  assert.equal(button(html), "Update token");
  assert.match(html, /href="#settings" data-key="banner-settings"/);
  assert.match(words(view(readState("no-server"))), /No server is available in this location\. Choose another location\./);
  const ui = newUI();
  ui.location.countries = [{ code: "FR", name: "France" }];
  html = view(readState("no-server"), ui);
  assert.match(words(html), /No server is available in France, Paris\. Choose another location\.$/);
  assert.equal(button(html), "Change location");
  assert.match(html, /href="#location" data-key="banner-location"/);
});

test("no chosen app that runs is not 0 apps", () => {
  const state = down({ code: "no_handshake" }, { apps: [app("Radarr", { running: false, protection: "stopped" })] });
  assert.match(words(view(state)), /The VPN is down\. Your chosen apps will have no internet access if they start now\./);
});

test("a leak is told as a leak, also when the kill switch is on and the VPN drops", () => {
  const leak = { app: "Radarr", dnsLeak: true }, change = { protection: "exposed", leak, apps: [app("Radarr", { protection: "exposed" })] };
  assert.equal(words(view(down({ state: "connected" }, change))), "Apps exposed The leak test found that the DNS requests of Radarr use your home connection.");
  const html = view(down({}, { ...change, leak: null }));
  assert.equal(words(html), "Apps exposed The last leak test found a leak. You can test again when the VPN is back.");
  assert.doesNotMatch(html, /kill switch is off|>Home connection</);
});

test("chosen apps that no rule covers: the banner, without a button", () => {
  const html = view({ ...readState("connected"), protection: "unknown" });
  assert.equal(words(html), "Status unknown App VPN can't protect your chosen apps now. Check that they are still installed.");
  assert.equal(button(html), undefined);
});

test("no answer or failed rules: a notice says it, no banner and no address", () => {
  for (const html of [view(readState("rules-failed")), view(readState("connected"), newUI({ stale: true }))]) {
    assert.equal(words(html), "");
    assert.match(text(rowOf(html, "qBittorrent")), /Unknown - Not available/);
  }
});

test("Docker apps have their group, and a switch only to turn an old choice off", () => {
  const state = readState("connected");
  let html = view(state);
  assert.match(text(html), /Docker apps Home Assistant Docker app, not supported yet/);
  assert.doesNotMatch(rowOf(html, "Home Assistant"), /switch/);
  state.apps.find((a) => a.docker).selected = true;
  html = view(state);
  assert.match(rowOf(html, "Home Assistant"), /colspan="2".*aria-checked="true"/);
});

test("without any app the page says how to get one", () => {
  const html = view(readState("no-app-listed"));
  assert.match(text(html), /No app can use the VPN yet Apps with full access to the NAS can't use it\. Install another app from the App Center and it will appear here\./);
  assert.doesNotMatch(html, /<table|apps chosen/);
});

test("apps to choose again and missing apps keep their place, with help for everyone", () => {
  const state = readState("recovered"), html = view(state);
  const shown = [...html.matchAll(/<tr role="row"><th role="rowheader" scope="row">([^<]*)/g)].map((m) => m[1]);
  assert.deepEqual(shown, [...state.apps.filter((a) => !a.docker), ...state.apps.filter((a) => a.docker)].map((a) => a.title));
  for (const [title, name, word, help] of [["Jellyfin", "jellyfin", "Choose again", "Your choice for this app was lost. Turn its switch on to use the VPN. To stop using it, turn the switch on, then off."],
    ["gone", "gone", "Not found", "App VPN can't find this app now. Its protection stays in place. Turn its switch off if you uninstalled it."]]) {
    const row = rowOf(html, title);
    assert.match(text(row), new RegExp(word + " - Not available"));
    assert.ok(row.includes(`aria-describedby="help-${name}"`));
    assert.ok(html.replaceAll("&#39;", "'").includes(`id="help-${name}">${help}</td>`));
  }
});

test("the switches and the banner send explicit values", () => {
  const calls = [], ctx = { change: (...args) => calls.push(args) };
  const el = (on) => ({ dataset: { name: "sonarr" }, getAttribute: () => on });
  apps.on.click.app(el("true"), ctx);
  apps.on.click.app(el("false"), ctx);
  apps.on.click.killon(null, ctx);
  apps.on.click.reconnect(null, ctx);
  assert.deepEqual(calls, [["apps", { name: "sonarr", on: false }], ["apps", { name: "sonarr", on: true }], ["options", { killSwitch: true }], ["reconnect"]]);
});
