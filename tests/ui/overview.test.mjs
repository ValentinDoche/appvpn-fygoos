// Overview: one test by state of design/README.md, with the texts of design/COPY.md.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { createStore } from "../../src/appvpn/ui/core.js";
import { overview } from "../../src/appvpn/ui/overview.js";
import { readState, stateNames } from "./states.mjs";

const COUNTRIES = [{ code: "FR", name: "France", servers: 40, cities: [{ name: "Paris", servers: 20 }] }];

function show(name, change = {}, uiChange = {}) {
  const { ui } = createStore({ fetch() {}, changed() {} });
  ui.location = { countries: COUNTRIES };
  ui.overview = overview.init();
  Object.assign(ui, uiChange);
  const state = readState(name);
  for (const [key, value] of Object.entries(change)) {
    state[key] = value && typeof value === "object" && !Array.isArray(value) ? { ...state[key], ...value } : value;
  }
  return parts(overview.render(state, ui));
}

const words = (html) => html.replace(/<svg.*?<\/svg>/gs, "").replace(/<[^>]*>/g, " ")
  .replace(/&#39;/g, "'").replace(/&amp;/g, "&").replace(/\s+/g, " ").replace(/ ([.,])/g, "$1").trim();

function parts(html) {
  const cut = (from, to) => html.slice(html.indexOf(from), html.indexOf(to, html.indexOf(from)));
  const card = (name) => cut(`data-region="${name}">`, "</section>").replace(/^[^>]*>/, "");
  const raw = { header: cut("<header", "</header>"), banner: card("banner") + "</section>", connection: card("connection"), speed: card("speed"), apps: card("apps"), leak: card("leak") };
  return { html, raw, ...Object.fromEntries(Object.entries(raw).map(([k, v]) => [k, words(v)])) };
}

const tone = (view) => view.raw.banner.match(/class="banner ?(\w*)/)[1];
const runs = (view) => !/data-action="leaktest"[^>]* disabled/.test(view.raw.leak);
const DOWN = "- Not available";

test("connected", () => {
  const v = show("connected", { leakRunning: false });
  assert.equal(v.banner, "Protected 2 apps use the VPN in France, Paris.");
  assert.equal(tone(v), "ok");
  assert.equal(v.header, "Overview NordVPN · WireGuard Reconnect");
  assert.match(v.connection, /^Connection Change location France, Paris VPN IP address 198\.51\.100\.24 Server fr842\.nordvpn\.com Connected for/);
  assert.match(v.speed, /Last 10 minutes\. This connection: 84 GB down, 2\.1 GB up\.$/);
  assert.match(v.raw.speed, /class="upl"/);
  assert.equal(v.leak, "Leak test Run test Not tested yet Checks what websites see when an app uses the VPN: its IP address, DNS and IPv6. Takes up to 40 s.");
  assert.ok(runs(v));
  assert.doesNotMatch(v.html, /Port forwarding|Disconnect|Pause/);
});

test("every provider name goes under the title in a narrow window", () => {
  for (const name of ["signed-in-login", "connected", "wireguard", "signed-in-key", "signed-in-brand-file"]) {
    assert.match(show(name).raw.header, /<span class="muted provider">/, name);
  }
  assert.equal(show("signed-in-login").header, "Overview Private Internet Access · WireGuard Reconnect");
});

test("one app, or none that runs", () => {
  const apps = readState("connected").apps, only = (n) => apps.map((a, i) => ({ ...a, running: a.running && (!a.selected || i < n) }));
  assert.equal(show("connected", { apps: only(1) }).banner, "Protected 1 app uses the VPN in France, Paris.");
  assert.equal(show("connected", { apps: only(0) }).banner, "Protected None of your chosen apps is running.");
  assert.match(show("blocked", { apps: only(1) }).banner, /^Apps blocked The VPN is down\. 1 app has no internet access until it is back\./);
  assert.match(show("blocked", { apps: only(0) }).banner, /^Apps blocked The VPN is down\. Your chosen apps will have no internet access if they start now\./);
  assert.match(show("connecting", { apps: only(0) }).banner, /^Apps blocked Connecting to France, Paris\. Your chosen apps will have no internet access if they start now\./);
  assert.match(show("connecting-exposed", { apps: only(0) }).banner, /the kill switch is off\. Your chosen apps will use your home connection if they start now\./);
  assert.match(show("exposed", { apps: only(0) }).banner, /of your NAS\. Your chosen apps will use your home connection if they start now\./);
});

test("connected, nothing sent", () => {
  const v = show("connected", { totalDown: 0, totalUp: 0 });
  assert.equal(v.speed, "Speed Download 0 B/s Upload 0 B/s No traffic yet.");
  assert.doesNotMatch(v.raw.speed, /class="down"/);
});

test("connecting", () => {
  const v = show("connecting");
  assert.equal(v.banner, "Apps blocked Connecting to France, Paris. 2 apps have no internet access until the VPN is connected.");
  assert.equal(tone(v), "warn");
  assert.match(v.raw.banner, /class="spin"/);
  assert.match(v.connection, /Server Trying fr842\.nordvpn\.com, attempt 1/);
  assert.equal(v.speed, `Speed Download ${DOWN} Upload ${DOWN} The speed appears here when the VPN is connected.`);
  assert.equal(v.leak, "Leak test Run test Not tested yet You can test when the VPN is connected.");
  assert.ok(!runs(v));
  const looking = show("connecting", { status: { server: "", country: "", city: "", attempt: 2 } }, { location: { countries: null } });
  assert.match(looking.banner, /^Apps blocked Connecting\. 2 apps/);
  assert.match(looking.connection, /Looking for a server, attempt 2/);
  assert.doesNotMatch(looking.html, /FR\b/);
  assert.match(show("connecting", { status: { attempt: 0 } }).connection, /Waiting for fr842\.nordvpn\.com/);
});

test("connecting, exposed", () => {
  const v = show("connecting-exposed");
  assert.equal(v.banner, "Apps exposed The VPN is connecting and the kill switch is off. 2 apps may use your home connection. Turn on the kill switch");
  assert.equal(tone(v), "alarm");
  assert.doesNotMatch(v.raw.banner, /class="spin"/);
});

test("reconnecting", () => {
  const v = show("reconnecting");
  assert.equal(v.banner, "Apps blocked Reconnecting. 2 apps have no internet access until the VPN is connected.");
  assert.match(v.leak, /^Leak test Tested with qBittorrent, Run again No leak at the last test The VPN was connected then\. You can test again when it is back\.$/);
  assert.doesNotMatch(v.raw.leak, /verdict ok/);
  assert.ok(!runs(v));
});

test("blocked: Reconnect is in the banner only", () => {
  const v = show("blocked");
  assert.equal(v.banner, "Apps blocked The VPN is down. 2 apps have no internet access until it is back. Reconnect");
  assert.match(v.raw.banner, /class="next"><span class="num" data-until="2026-12-23T14:22:00Z"/);
  assert.equal(v.header, "Overview NordVPN · WireGuard");
  assert.match(v.connection, new RegExp(`France, Paris VPN IP address ${DOWN} Server ${DOWN} Connected for ${DOWN}`));
  assert.doesNotMatch(v.raw.speed, /class="down"/);
});

test("exposed", () => {
  const v = show("exposed", { status: { code: "no_handshake" } });
  assert.equal(v.banner, "Apps exposed The VPN is down and the kill switch is off. 2 apps use your home connection. Turn on the kill switch");
  assert.equal(tone(v), "alarm");
  assert.equal(show("exposed").banner, "Apps exposed The request to NordVPN failed. Check the internet connection of your NAS. 2 apps use your home connection. Turn on the kill switch");
});

test("no app", () => {
  const v = show("no-app");
  assert.equal(v.banner, "No app uses the VPN Choose the apps that should use it. Choose apps");
  assert.equal(v.leak, "Leak test Run test No app to test Choose at least one app first. The test runs as one of your apps.");
  assert.ok(!runs(v));
  assert.match(show("no-app", { apps: [] }).apps, /No app can use the VPN yet Apps with full access to the NAS can't use it\./);
});

test("not responding", () => {
  const v = show("leak-passed", {}, { stale: true, updatedAt: 1 });
  assert.equal(v.banner, "Status unknown App VPN is not responding. The information below is from. Try again");
  assert.match(v.html, /class="grid2 stale"/);
  assert.match(v.raw.header, /data-action="reconnect"[^>]* disabled/);
  assert.match(v.apps, /qBittorrent Unknown/);
  assert.ok(!runs(v));
});

test("rules failed", () => {
  const text = "Status unknown The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center.";
  assert.equal(show("rules-failed").banner, text);
  assert.ok(show("rules-failed", { status: { state: "error", code: "no_handshake", error: "Other." } }).banner.startsWith(text));
});

test("chosen apps that no rule covers", () => {
  assert.equal(show("connected", { protection: "unknown" }).banner, "Status unknown App VPN can't protect your chosen apps now. Check that they are still installed. Choose apps");
});

test("refused token", () => {
  const v = show("bad-token");
  assert.equal(v.banner, "Apps blocked NordVPN refused your token. Update it to connect again. Update token");
  assert.match(v.raw.banner, /href="#settings"/);
  assert.match(v.raw.header, /data-action="reconnect"/);
  assert.equal(show("bad-token", { protection: "exposed", killSwitch: false }).banner,
    "Apps exposed NordVPN refused your token. Update it to connect again. 2 apps use your home connection. Turn on the kill switch");
});

test("no server", () => {
  assert.equal(show("no-server").banner, "Apps blocked No server is available in France, Paris. Choose another location. Change location");
  assert.equal(show("no-server", {}, { location: { countries: null } }).banner, "Apps blocked No server is available in this location. Choose another location. Change location");
});

test("leak test running", () => {
  for (const v of [show("connected"), show("leak-passed", {}, { testing: true })]) {
    assert.equal(v.leak, "Leak test Testing… Testing… This takes up to 40 s.");
    assert.ok(!runs(v));
  }
});

test("leak test passed", () => {
  const v = show("leak-passed");
  assert.equal(v.leak, "Leak test Tested with qBittorrent, Run again No leak found IP address 198.51.100.24, France DNS Goes through the VPN IPv6 Blocked Kill switch On");
  assert.match(show("leak-passed", { ipv6Blocked: false }).leak, /IPv6 Not available/);
});

test("a passed leak test is not shown once the rules failed", () => {
  for (const leak of [null, readState("leak-passed").leak]) {
    const v = show("rules-failed", { leak });
    assert.equal(v.leak, "Leak test Run test Last result no longer applies App VPN will test again when the protection is back.");
    assert.doesNotMatch(v.html, /No leak found|verdict ok/);
  }
  assert.match(show("rules-failed", { lastLeak: null }).leak, /Not tested yet/);
  assert.match(show("rules-failed", { leak: readState("leak-found").leak }).leak, /leak found/);
});

test("leak found", () => {
  const both = show("leak-found");
  assert.equal(both.banner, "Apps exposed The leak test found that qBittorrent shows your home IP address.");
  assert.match(both.leak, /IP address and DNS leak found IP address 192\.0\.2\.1, your home IP address DNS Goes outside the VPN/);
  assert.equal(both.raw.leak.match(/<dd class="bad"><svg/g).length, 2);
  const dns = show("leak-dns");
  assert.equal(dns.banner, "Apps exposed The leak test found that the DNS requests of qBittorrent use your home connection.");
  assert.match(dns.leak, / DNS leak found IP address 198\.51\.100\.24, France/);
  const ipv6 = show("leak-found", { leak: { homeIP: false, dnsLeak: false, ipv6: true } });
  assert.equal(ipv6.banner, "Apps exposed The leak test found that qBittorrent can use IPv6 outside the VPN.");
  assert.match(ipv6.leak, /IPv6 leak found.*IPv6 Not blocked/);
  const ip = show("leak-found", { leak: { dnsLeak: false } });
  assert.match(ip.leak, /Run again IP address leak found/);
  assert.match(show("leak-found", { leak: { ipv6: true } }).leak, /Run again Leak found/);
  assert.equal(show("leak-found", { leak: null }).banner, "Apps exposed The last leak test found a leak. Run the test again.");
  for (const name of ["blocked", "connecting"]) {
    const v = show(name, { protection: "exposed" });
    assert.match(v.banner, /^Apps exposed The last leak test found a leak\. You can test again when the VPN is back\./, name);
    assert.ok(!runs(v), name);
  }
});

test("leak test blocked", () => {
  const v = show("leak-blocked");
  assert.equal(v.leak, "Leak test Tested with qBittorrent, Run again Blocked qBittorrent has no internet access while the VPN is down. IP address None DNS No answer IPv6 Blocked");
  assert.ok(!runs(v));
});

test("leak test not conclusive", () => {
  const text = "Test not conclusive No leak was seen, but App VPN could not confirm every result. ";
  assert.ok(show("leak-inconclusive").leak.endsWith(text + "Run the test again."));
  assert.ok(show("leak-inconclusive", { provider: "wireguard", account: { sign: "file" } }).leak.endsWith(text + "This can happen each time with a WireGuard file that uses a public DNS server."));
});

test("IPv6 open", () => {
  const v = show("leak-ipv6-open");
  assert.equal(tone(v), "ok");
  assert.match(v.leak, /IPv6 is not blocked qBittorrent can use your home IPv6 address, outside the VPN\. Block IPv6$/);
});

test("leak test that could not run, and an old leak", () => {
  assert.match(show("leak-passed", { leak: { error: "The test could not run" } }).leak, /Run again The test could not run Try again\. If it happens again, download the diagnostics in Settings\./);
  assert.match(show("blocked", { lastLeak: { verdict: "leak" } }).leak, /Leak at the last test/);
  assert.match(show("blocked", { lastLeak: { verdict: "inconclusive" } }).leak, /Last test not conclusive/);
  assert.match(show("blocked", { lastLeak: { verdict: "blocked" } }).leak, /Run test Not tested yet The VPN is down\. You can test when it is connected again\./);
});

test("WireGuard file", () => {
  const v = show("wireguard");
  assert.equal(v.header, "Overview WireGuard file Reconnect");
  assert.equal(v.banner, "Protected 2 apps use the VPN.");
  assert.match(v.connection, /^Connection Replace file office-fr\.conf VPN IP address 198\.51\.100\.24 Server address vpn\.example\.com/);
  assert.match(show("wireguard", { account: null }).connection, /Replace file WireGuard file VPN/);
  const connecting = show("wireguard", { protection: "connecting", status: { state: "connecting", attempt: 2 } });
  assert.equal(connecting.banner, "Apps blocked Connecting with your WireGuard file. 2 apps have no internet access until the VPN is connected.");
  assert.match(connecting.connection, /Server address Connecting, attempt 2/);
  assert.doesNotMatch(connecting.html, /vpn\.example\.com/);
  const error = "The VPN server does not answer. If it lasts, download a new file from your provider and replace this one.";
  assert.equal(show("wireguard", { protection: "blocked", status: { state: "error", code: "no_handshake", error } }).banner, `Apps blocked ${error} Reconnect`);
  assert.match(show("wireguard", { protection: "blocked", status: { state: "error", code: "invalid_file", error: "Bad." } }).banner, /Bad\. Replace file$/);
});

test("the file of a brand: its name in the header, and all the rest as a WireGuard file", () => {
  for (const [provider, providerName] of [["protonvpn", "Proton VPN"], ["ipvanish", "IPVanish"]]) {
    const as = (change) => show("signed-in-brand-file", { provider, providerName, ...change }), v = as({});
    assert.equal(v.header, `Overview ${providerName} · WireGuard Reconnect`);
    assert.equal(v.banner, "Protected 2 apps use the VPN.");
    assert.match(v.connection, /^Connection Replace file proton-nl\.conf VPN IP address 198\.51\.100\.24 Server address 203\.0\.113\.80/);
    const connecting = as({ protection: "connecting", status: { state: "connecting", attempt: 1 } });
    assert.match(connecting.banner, /^Apps blocked Connecting with your WireGuard file\./);
    assert.ok(!connecting.html.includes("203.0.113.80"));
    const down = (code) => as({ protection: "blocked", status: { state: "error", code, error: "The sentence." } }).banner;
    assert.equal(down("no_handshake"), "Apps blocked The sentence. Reconnect");
    assert.equal(down("invalid_file"), "Apps blocked The sentence. Replace file");
  }
});

test("a private key that gets no answer: the sentence of the server, and Update key", () => {
  const { error } = readState("key-no-answer").status, v = show("key-no-answer");
  assert.equal(v.banner, `Apps blocked ${error} Update key`);
  assert.match(v.raw.banner, /href="#settings"/);
  assert.equal(v.header, "Overview Surfshark · WireGuard Reconnect"); // still there, to try again
  assert.equal(show("key-no-answer", { protection: "exposed", killSwitch: false }).banner, `Apps exposed ${error} 2 apps use your home connection. Turn on the kill switch`);
  for (const code of ["bad_credentials", "invalid_key"]) {
    assert.equal(show("key-no-answer", { status: { code, error: "Missing." } }).banner, "Apps blocked Missing. Update key", code);
  }
  assert.match(show("key-no-answer", { status: { code: "", error: "The VPN connection was lost." } }).banner, /was lost\. Reconnect$/);
});

test("in a narrow window the header fits and the button of the banner goes under its sentence", () => {
  const css = readFileSync(new URL("../../src/appvpn/ui/app.css", import.meta.url), "utf8");
  const block = (query) => css.match(new RegExp("@media \\(" + query + "\\) \\{(.*?)\\n\\}", "s"))[1];
  assert.match(block("max-width: 1099.98px"), /^  \.banner, \.notice \{ flex-wrap: wrap; \}$/m);
  assert.match(block("max-width: 820.98px"), /^  \.top, \.top\.brand \{ height: auto; min-height: 52px; flex-wrap: wrap; /m);
  assert.match(block("max-width: 559.98px"), /^  \.top > \.provider, .* \{ order: 1; flex: 1 1 100%; \}$/m);
  assert.match(block("max-width: 559.98px"), /^  \.banner > \.btn, \.notice > \.btn \{ flex: 1 1 100%; \}$/m);
});

test("the list of apps can be scrolled with the keyboard", () => {
  assert.match(show("connected").raw.apps, /<div class="applist" role="group" aria-label="Apps" tabindex="0" data-scroll="apps" data-key="applist">/);
});

test("long names are cut, with the whole name in a title", () => {
  const file = "a".repeat(59) + ".conf", app = "b".repeat(41);
  assert.ok(show("wireguard", { account: { fileName: file } }).raw.connection.includes(`<p class="place cut" title="${file}">${file}</p>`));
  assert.ok(show("leak-passed", { leak: { app } }).raw.leak.includes(`<span class="cut" title="${app}">Tested with ${app}</span>`));
});

test("refused login", () => {
  const status = { state: "error", code: "bad_credentials", error: "Refused." }, change = { protection: "blocked", status };
  assert.equal(show("signed-in-login", change).banner, "Apps blocked Refused. Update password");
  assert.equal(show("signed-in-login", { ...change, account: { sign: "later" } }).banner, "Apps blocked Refused.");
  assert.ok(!show("signed-in-login").html.includes("p1234567"));
});

test("the token end is not on this page, and the server never in the banner", () => {
  for (const name of stateNames.filter((n) => n !== "signed-out" && readState(n).signedIn)) {
    const v = show(name), { account, status } = readState(name);
    if (account?.tokenEnd) assert.ok(!v.html.includes(account.tokenEnd), name);
    if (status.server) assert.ok(!v.banner.includes(status.server), name);
  }
});
