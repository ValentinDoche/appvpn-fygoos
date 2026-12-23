// The Settings page: its states, its dialogs, and what it sends.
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
  ctx.pick = (file) => { settings.on.change["replace-file"]({ files: file ? [file] : [], value: "x" }, ctx); return settled(); };
  ctx.dialogText = () => { const d = ctx.dialog.content(ctx.state, ui); return d && [d.title, plain(d.body), d.ok]; };
  return ctx;
}

function setClipboard(clipboard) {
  Object.defineProperty(globalThis, "navigator", { value: { clipboard }, configurable: true });
}

const file = (change = {}) => ({ name: "office-nl.conf", size: CONF.length, text: async () => CONF, ...change });

test("the texts of the page are those of COPY.md", () => {
  const known = (text) => COPY.includes(`| ${text} |`) || COPY.includes(` ${text} `);
  const cases = {
    default: setup(), wireguard: setup("wireguard"), exposed: setup("exposed"),
    off: setup("connected", { change: { killSwitch: false } }), noEnd: setup("connected", { change: { account: { provider: "nordvpn" } } }),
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
      if (["N", "WG", "NordVPN", "WireGuard file", "office-fr.conf", "App VPN 0.4.0-1", "Settings"].includes(text) || /^Token ending in \w{4}$/.test(text)) continue;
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
  assert.match(setup("exposed").html, /The kill switch is off and the VPN is down\./);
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

test("the kill switch dialog lists the chosen apps and follows the VPN", () => {
  const app = (title, change) => ({ name: title, title, running: true, selected: true, ...change });
  const ctx = setup("connected", { change: { apps: [app("A"), app("B", { running: false }), app("C", { selected: false, recovered: true }), app("Z", { selected: false })] } });
  ctx.click("killSwitch");
  const title = "Turn off the kill switch?";
  assert.deepEqual(ctx.dialogText(), [title, "If the VPN drops, these apps will use your home connection:A, B, C", "Turn off"]);
  ctx.state.apps.push(app("D"), app("E"));
  assert.match(ctx.dialogText()[1], /:A, B, C and 2 more$/);
  ctx.state.status.state = "error";
  assert.deepEqual(ctx.dialogText(), [title, "The VPN is down. Turning off the kill switch exposes 4 apps now.A, B, C and 2 more will use your home connection until the VPN is back.", "Turn off now"]);
  ctx.state.apps = [app("A")];
  assert.match(ctx.dialogText()[1], /exposes 1 app now\./);
  ctx.state.apps = [app("A", { running: false })];
  assert.deepEqual(ctx.dialogText(), [title, "The VPN is down, but none of your chosen apps is running.A will use your home connection if it starts before the VPN is back.", "Turn off now"]);
  ctx.state.apps.push(app("B", { running: false }));
  assert.match(ctx.dialogText()[1], /A, B will use your home connection if they start before/);
  ctx.state.apps = [app("<b>x", { docker: true })];
  assert.deepEqual(ctx.dialogText(), [title, "If the VPN drops, the apps you choose later will use your home connection.", "Turn off"]);
  ctx.state.killSwitch = false;
  assert.equal(ctx.dialogText(), null, "already off: nothing to confirm");
});

test("the sign-out dialog counts the apps that lose the protection", async () => {
  const out = (name, change) => { const ctx = setup(name, { change }); ctx.click("signout"); return ctx; };
  const n = readState("recovered").apps.filter((a) => a.selected || a.recovered).length;
  assert.deepEqual(out("recovered").dialogText(), ["Sign out of NordVPN?", `Your token is deleted from the NAS and ${n} apps will use your home connection.`, "Sign out"]);
  assert.equal(out("no-app").dialogText()[1], "Your token is deleted from the NAS.");
  assert.deepEqual(out("wireguard").dialogText(), ["Remove your WireGuard file?", "You are signed out, the file is deleted from the NAS and 3 apps will use your home connection.", "Sign out"]);
  assert.equal(out("wireguard", { apps: [] }).dialogText()[1], "You are signed out and the file is deleted from the NAS.");
  const ctx = out("connected");
  await ctx.dialog.run();
  assert.deepEqual(ctx.calls, [["signout", {}]]);
});

test("a dialog closes when the change is done but the rules are not", async () => {
  for (const code of ["rules_remain", "rules_failed"]) {
    const ctx = setup("connected", { fail: failure("Later.", code, 500) });
    ctx.click("signout");
    await ctx.dialog.run();
    assert.deepEqual(ctx.calls.at(-1), ["refresh"], "the notice under the header needs the new state");
  }
  const ctx = setup("connected", { fail: failure("Your change could not be saved.", "") });
  ctx.click("signout");
  await assert.rejects(ctx.dialog.run(), /could not be saved/);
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

test("a new file is sent only once confirmed, and never shown", async () => {
  const ctx = setup("wireguard");
  await ctx.pick(file());
  assert.deepEqual(ctx.calls, []);
  assert.deepEqual(ctx.dialogText(), ["Replace office-fr.conf?",
    "The VPN reconnects with office-nl.conf and the old file is deleted from the NAS. Your choice of apps stays the same." +
    "Your apps have no internet access until the VPN is connected.", "Replace file"]);
  ctx.state.killSwitch = false;
  assert.match(ctx.dialogText()[1], /Your apps may use your home connection until the VPN is connected\./);
  await ctx.dialog.run();
  assert.deepEqual(ctx.calls, [["signin", { provider: "wireguard", conf: CONF, confName: "office-nl.conf" }]]);
  assert.doesNotMatch(ctx.html + JSON.stringify(ctx.ui) + ctx.dialogText(), /not-a-real-key/);

  const unnamed = setup("wireguard", { change: { account: { provider: "wireguard" } } });
  await unnamed.pick(file({ name: "<img>.conf" }));
  assert.equal(unnamed.dialogText()[0], "Replace your WireGuard file?");
  assert.doesNotMatch(unnamed.dialog.content(unnamed.state).body, /<img>/);
});

test("a file that can't be used is refused in the card, without a dialog", async () => {
  const ctx = setup("wireguard");
  await ctx.pick(file({ size: 32769 }));
  assert.match(ctx.html, /This file is too large for a WireGuard file\. Choose another one\./);
  await ctx.pick(file({ text: async () => { throw new Error("gone"); } }));
  assert.match(ctx.html, /This file could not be read\. Choose it again\./);
  assert.equal(ctx.dialog, null);
  await ctx.pick(null);
  assert.equal(ctx.dialog, null);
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
