// The Settings page: its states, and what it sends. Its dialogs: dialog.test.mjs.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { mainHTML } from "../../src/appvpn/ui/frame.js";
import { settings } from "../../src/appvpn/ui/settings.js";
import { readState } from "./states.mjs";

const COPY = readFileSync(new URL("../../design/COPY.md", import.meta.url), "utf8").replace(/\r?\n/g, " ");
const TOKEN = "typed-token-not-a-real-one";
const CONF = "[Interface]\nPrivateKey = not-a-real-key";

const plain = (html) => html.replace(/<svg.*?<\/svg>/g, "").replace(/<[^>]*>/g, "").replace(/&#39;/g, "'").replace(/&amp;/g, "&");
const settled = () => new Promise((done) => setTimeout(done, 5));
const failure = (message, code, status = 400) => Object.assign(new Error(message), { code, status });

// setup gives the page a state and a window that records what it asks.
function setup(name = "connected", { fail, change = {} } = {}) {
  const ui = { stale: false, busy: false, testing: false, error: "", errorCode: "", updatedAt: 1, settings: settings.init() };
  const calls = [], state = { ...readState(name), ...change };
  const ctx = {
    state, ui, calls, dialog: null, html: "",
    render() { ctx.html = settings.render(ctx.state, ui); },
    async refresh() { calls.push(["refresh"]); },
    async send(path, body) { calls.push([path, body]); ctx.render(); if (fail) throw fail; },
    async change(path, body) { calls.push([path, body]); return !fail; },
    async request(path, body, { read }) { calls.push([path, body, read]); if (fail) throw fail; return "the report"; },
    confirm(content, run) { ctx.dialog = { content, run }; return Promise.resolve(false); }
  };
  ctx.render();
  // Just enough of a page for the actions that touch it.
  const fields = {};
  globalThis.document = {
    activeElement: null, body: { append() {} }, hasFocus: () => true, execCommand: () => false,
    querySelector: (q) => fields[q.match(/data-key="([^"]+)"/)[1]] ??= { value: "", focus() { this.focused = true; } },
    createElement: () => ({ select() {}, remove() { calls.push(["textarea removed"]); } })
  };
  ctx.field = (key) => document.querySelector(`[data-key="${key}"]`);
  ctx.click = (action) => settings.on.click[action]({}, ctx);
  ctx.save = (value) => { ctx.field("new-token").value = value; settings.on.submit["save-token"]({ querySelector: () => ctx.field("new-token") }, ctx); return settled(); };
  ctx.pick = (file) => { const input = { files: file ? [file] : [], value: "x" }; settings.on.change["replace-file"](input, ctx); return input; };
  ctx.dialogText = () => { const d = ctx.dialog.content(ctx.state, ui); return d && [d.title, plain(d.body), d.ok]; };
  return ctx;
}

function setClipboard(clipboard) {
  Object.defineProperty(globalThis, "navigator", { value: { clipboard }, configurable: true });
}

const file = () => ({ name: "office-nl.conf", size: CONF.length, text: async () => CONF });

test("the texts of the page are those of COPY.md", () => {
  const known = (text) => COPY.includes(`| ${text} |`) || COPY.includes(` ${text} `);
  const cases = {
    default: setup(), wireguard: setup("wireguard"), exposed: setup("exposed"),
    off: setup("connected", { change: { killSwitch: false } }), noEnd: setup("connected", { change: { account: { provider: "nordvpn" } } }),
    offConnecting: setup("connecting-exposed"), offNoApp: setup("no-app", { change: { killSwitch: false } }),
    offIdle: setup("exposed", { change: { apps: readState("exposed").apps.map((a) => ({ ...a, running: false })) } }),
    noName: setup("wireguard", { change: { account: { provider: "wireguard" } } })
  };
  for (const change of [{ editing: true }, { editing: true, saving: true }, { copied: {} }]) {
    const ctx = cases[JSON.stringify(change)] = setup();
    Object.assign(ctx.ui.settings, change);
    ctx.render();
  }
  for (const [name, ctx] of Object.entries(cases)) {
    for (const [, raw] of ctx.html.replace(/<svg.*?<\/svg>/g, "").matchAll(/>([^<]+)</g)) {
      const text = raw.replace(/&#39;/g, "'");
      if (["NordVPN", "WireGuard file", "office-fr.conf", "App VPN 0.4.0-1", "Settings"].includes(text) || /^Token ending in \w{4}$/.test(text)) continue;
      assert.ok(known(text), `${name}: "${text}" is not in COPY.md`);
    }
  }
  assert.match(cases.noEnd.html, />Token saved</);
  assert.match(cases.noName.html, />File saved</);
  assert.match(cases.wireguard.html, />office-fr\.conf</);
  assert.doesNotMatch(cases.wireguard.html, /Update token/);
});

test("the kill switch notice says whether the VPN is up", () => {
  const off = { killSwitch: false };
  assert.doesNotMatch(setup().html, /The kill switch is off/);
  assert.match(setup("connected", { change: off }).html, /If the VPN drops, the apps that use it will use your home connection\./);
  assert.match(setup("exposed").html, /The kill switch is off and the VPN is down\. The apps that use it are on your home connection now\./);
  assert.match(setup("connecting-exposed").html, /The VPN is connecting and the kill switch is off\. The apps that use it may use your home connection\./);
  const stopped = readState("exposed").apps.map((a) => ({ ...a, running: false }));
  assert.match(setup("exposed", { change: { apps: stopped } }).html, /VPN is down\. Your chosen apps will use your home connection if they start now\./);
  for (const name of ["exposed", "connecting-exposed", "connected"]) {
    const html = setup(name, { change: { ...off, apps: readState("no-app").apps } }).html;
    assert.match(html, /The kill switch is off\. If the VPN drops, the apps you choose later will use your home connection\./, name);
    assert.doesNotMatch(html, /now\.|may use/, name);
  }
});

test("Block IPv6 is shown on and locked while the kill switch is on", () => {
  const ipv6 = (change) => setup("connected", { change }).html.match(/<button[^>]*data-key="blockIPv6"[^>]*>/)[0];
  assert.match(ipv6({ killSwitch: true, blockIPv6: false }), /aria-checked="true".* disabled/);
  assert.match(ipv6({ killSwitch: false, blockIPv6: false }), /aria-checked="false"[^>]*data-key="blockIPv6">/);
  assert.match(ipv6({ killSwitch: false, blockIPv6: true }), /aria-checked="true"[^>]*data-key="blockIPv6">/);
});

test("the options are sent as explicit values, and only the changed one", async () => {
  const on = setup("exposed");
  on.click("killSwitch");
  on.click("blockIPv6");
  assert.equal(on.dialog, null);
  assert.deepEqual(on.calls, [["options", { killSwitch: true }], ["options", { blockIPv6: true }]]);

  const off = setup();
  off.click("killSwitch");
  assert.deepEqual(off.calls, [], "nothing before the confirmation");
  await off.dialog.run();
  assert.deepEqual(off.calls, [["options", { killSwitch: false }]]);
});

test("signed out with rules left, the window says so", () => {
  const state = { ...readState("signed-out"), rulesFailed: true }, ui = { signin: { provider: "" }, error: "" };
  assert.match(plain(mainHTML(state, ui, "signin")), /You are signed out, but some apps may stay blocked\./);
});

test("the token form replaces the provider, checks the token and never shows it", async () => {
  const ctx = setup();
  ctx.click("update-token");
  assert.match(ctx.html, /New access token/);
  assert.doesNotMatch(ctx.html, /Token ending in|data-key="signout"/);
  assert.ok(ctx.field("new-token").focused);

  await ctx.save("  ");
  assert.match(ctx.html, /Paste your access token\./);
  assert.deepEqual(ctx.calls, []);
  settings.on.input["new-token"]({}, ctx);
  assert.doesNotMatch(ctx.html, /Paste your access token\./);

  let during = "";
  const render = ctx.render;
  ctx.render = () => { render(); during ||= ctx.html; };
  await ctx.save(` ${TOKEN} `);
  assert.match(during, /readonly>.*disabled><span class="busy spin".*Checking….* disabled>Cancel/);
  assert.match(during, /data-live="polite">Checking the new token</);
  assert.deepEqual(ctx.calls, [["signin", { provider: "nordvpn", token: TOKEN }]]);
  assert.match(ctx.html, /Token ending in/);
  assert.equal(ctx.field("new-token").value, "");
  assert.doesNotMatch(during + ctx.html + JSON.stringify(ctx.ui), new RegExp(TOKEN));
});

test("the account and its new token are those of the provider in use", async () => {
  const ctx = setup("connected", { change: { provider: "mullvad", providerName: "Mullvad" } });
  assert.match(ctx.html, />M<\/span><div class="grow who"><b title="Mullvad">Mullvad<\/b>/);
  ctx.click("update-token");
  assert.match(ctx.html, /id="token-help">Your apps and location stay the same\.<\/p>/);
  await ctx.save(TOKEN);
  assert.deepEqual(ctx.calls, [["signin", { provider: "mullvad", token: TOKEN }]]);
});

test("a refused token stays in the field, and the old one stays in use", async () => {
  const refused = "NordVPN did not accept this token. Check it or create a new one.";
  const ctx = setup("connected", { fail: failure(refused, "bad_credentials") });
  ctx.click("update-token");
  await ctx.save(TOKEN);
  assert.ok(plain(ctx.html).includes(refused + " Your current token is still in use."));
  assert.match(ctx.html, /aria-describedby="token-error token-help" aria-invalid="true"/);
  assert.equal(ctx.field("new-token").value, TOKEN);
  assert.doesNotMatch(ctx.html + JSON.stringify(ctx.ui), new RegExp(TOKEN));
  ctx.click("cancel-token");
  assert.equal(ctx.field("new-token").value, "");
  assert.match(ctx.html, /Token ending in/);
});

test("another failure does not speak about the old token", async () => {
  const ctx = setup("connected", { fail: failure("NordVPN received too many requests. Try again later.", "rate_limited") });
  ctx.click("update-token");
  await ctx.save(TOKEN);
  assert.match(ctx.html, /too many requests/);
  assert.doesNotMatch(ctx.html, /still in use/);
});

test("leaving the page during the check forgets the form", async () => {
  const ctx = setup("connected", { fail: failure("No.", "bad_credentials") });
  ctx.click("update-token");
  const saved = ctx.save(TOKEN);
  settings.enter(ctx);
  await saved;
  assert.match(ctx.html, /Token ending in/);
  assert.doesNotMatch(ctx.html, /still in use/);
});

test("sign out and a new file wait for the confirmation", async () => {
  const out = setup();
  out.click("signout");
  assert.deepEqual(out.calls, []);
  assert.equal(out.dialogText()[0], "Sign out of NordVPN?");
  await out.dialog.run();
  assert.deepEqual(out.calls, [["signout", undefined]]);

  const ctx = setup("wireguard");
  ctx.pick(null);
  assert.equal(ctx.dialog, null);
  const input = ctx.pick(file());
  assert.equal(input.value, "", "the same file can be chosen again");
  assert.deepEqual(ctx.calls, []);
  assert.equal(ctx.dialogText()[0], "Replace office-fr.conf?");
  await ctx.dialog.run();
  assert.deepEqual(ctx.calls, [["signin", { provider: "wireguard", conf: CONF, confName: "office-nl.conf" }]]);
  assert.doesNotMatch(ctx.html + JSON.stringify(ctx.ui), /not-a-real-key/);
});

test("a refused token opens the form at once, and is not said to be in use", async () => {
  const ctx = setup("bad-token", { fail: failure("NordVPN did not accept this token.", "bad_credentials") });
  settings.enter(ctx);
  assert.match(ctx.html, /New access token/);
  assert.ok(ctx.field("new-token").focused);
  await ctx.save(TOKEN);
  assert.match(ctx.html, /did not accept this token/);
  assert.doesNotMatch(ctx.html, /still in use/);
  const fine = setup();
  settings.enter(fine);
  assert.match(fine.html, /Token ending in/);
});

test("the diagnostics are copied, with or without the clipboard of the browser", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const turn = () => new Promise((done) => setImmediate(done));
  let clipboard = "";
  setClipboard({ writeText: async (text) => { clipboard = text; } });
  const ctx = setup();
  ctx.click("copy");
  await turn();
  assert.equal(clipboard, "the report");
  assert.deepEqual(ctx.calls, [["diagnostics", {}, "text"]]);
  assert.match(ctx.html, /<\/svg>Copied<.*data-live="polite">Diagnostics copied</);
  assert.doesNotMatch(ctx.html + JSON.stringify(ctx.ui), /the report/);
  t.mock.timers.tick(3000);
  assert.match(ctx.html, />Copy diagnostics</);

  setClipboard(undefined);
  const plainHTTP = setup();
  document.execCommand = () => true;
  plainHTTP.click("copy");
  await turn();
  assert.match(plainHTTP.html, />Diagnostics copied</);
  assert.deepEqual(plainHTTP.calls.at(-1), ["textarea removed"]);

  const refused = setup();
  refused.click("copy");
  await turn();
  assert.ok(plain(refused.html).includes("Can't copy here. Use Download diagnostics."));
  assert.deepEqual(refused.calls.at(-1), ["textarea removed"]);
});

test("a download that failed says so", async () => {
  const ctx = setup("connected", { fail: failure("No.", "") });
  ctx.click("download");
  await settled();
  assert.match(ctx.html, /The diagnostics could not be downloaded\. Try again\./);
});

test("the links open outside the window", () => {
  const links = [...setup().html.matchAll(/<a [^>]*>/g)].map((m) => m[0]);
  assert.equal(links.length, 2);
  for (const a of links) assert.match(a, /href="https:\/\/github\.com\/ValentinDoche\/appvpn-fygoos[^"]*" target="_blank" rel="noopener noreferrer"/);
});

test("the same failure of the rules is not said twice", () => {
  const ctx = setup("rules-failed");
  Object.assign(ctx.ui, { error: "Your change is saved. The protection could not be applied.", errorCode: "rules_failed" });
  assert.equal(plain(mainHTML(ctx.state, ctx.ui, "settings")).match(/The protection could not be applied/g).length, 1);
  Object.assign(ctx.ui, { error: "Your change could not be saved.", errorCode: "" });
  assert.match(mainHTML(ctx.state, ctx.ui, "settings"), /Your change could not be saved\./);
});

test("the provider and its token or file can be read whole, however narrow the window", () => {
  assert.match(setup().html, /<b title="NordVPN">NordVPN<\/b><span class="muted small" title="Token ending in (\w{4})">Token ending in \1<\/span>/);
  assert.match(setup("wireguard").html, /<b title="WireGuard file">WireGuard file<\/b><span class="muted small" title="office-fr\.conf">office-fr\.conf</);
  const evil = setup("wireguard", { change: { providerName: '"><img src=x>', account: { fileName: '"><img src=x>' } } });
  assert.doesNotMatch(evil.html, /<img/);
  const css = readFileSync(new URL("../../src/appvpn/ui/app.css", import.meta.url), "utf8");
  assert.match(css, /^\.setcard > \.line \{ flex-wrap: wrap; \}$/m);
  assert.match(css, /^\.who \{ flex: 1 1 160px; min-width: 0; \}$/m);
  assert.match(setup().html, /<\/p><div class="line"><button type="button" class="btn copy"/); // of the card itself: it wraps
});
