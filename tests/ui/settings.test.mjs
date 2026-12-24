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
  ctx.save = (value) => { ctx.field("new-token").value = value; settings.on.submit["save-credentials"]({ querySelector: () => ctx.field("new-token") }, ctx); return settled(); };
  ctx.pick = async (file) => { const input = { files: file ? [file] : [], value: "x" }; await settings.on.change["replace-file"](input, ctx); return input; };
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
    noName: setup("wireguard", { change: { account: { provider: "wireguard" } } }),
    key: setup("signed-in-key"), brand: setup("signed-in-brand-file"),
    login: setup("signed-in-login"), loginLost: setup("signed-in-login", { change: { account: { sign: "login" } } })
  };
  for (const change of [{ editing: true }, { editing: true, saving: true }, { editing: true, signError: "Enter your username.", at: "username" }, { editing: true, signError: "Enter your password.", at: "password" }]) {
    const ctx = cases["login " + JSON.stringify(change)] = setup("signed-in-login");
    Object.assign(ctx.ui.settings, change);
    ctx.render();
  }
  for (const change of [{ editing: true }, { editing: true, saving: true }, { editing: true, signError: "Paste your private key." }]) {
    const ctx = cases["key " + JSON.stringify(change)] = setup("signed-in-key");
    Object.assign(ctx.ui.settings, change);
    ctx.render();
  }
  for (const change of [{ editing: true }, { editing: true, saving: true }, { copied: {} }]) {
    const ctx = cases[JSON.stringify(change)] = setup();
    Object.assign(ctx.ui.settings, change);
    ctx.render();
  }
  for (const [name, ctx] of Object.entries(cases)) {
    for (const [, raw] of ctx.html.replace(/<svg.*?<\/svg>/g, "").matchAll(/>([^<]+)</g)) {
      const text = raw.replace(/&#39;/g, "'");
      if (["NordVPN", "Private Internet Access", "WireGuard file", "office-fr.conf", "Surfshark", "Proton VPN", "proton-nl.conf", "App VPN 0.4.0-1", "Settings"].includes(text) || /^Token ending in \w{4}$|^Signed in as p\d{7}$/.test(text)) continue;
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
  ctx.click("update-credentials");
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
  ctx.click("update-credentials");
  assert.match(ctx.html, /id="token-help">Your apps and location stay the same\.<\/p>/);
  await ctx.save(TOKEN);
  assert.deepEqual(ctx.calls, [["signin", { provider: "mullvad", token: TOKEN }]]);
});

test("a refused token stays in the field, and the old one stays in use", async () => {
  const refused = "NordVPN did not accept this token. Check it or create a new one.";
  const ctx = setup("connected", { fail: failure(refused, "bad_credentials") });
  ctx.click("update-credentials");
  await ctx.save(TOKEN);
  assert.ok(plain(ctx.html).includes(refused + " Your current token is still in use."));
  assert.match(ctx.html, /aria-describedby="token-error token-help" aria-invalid="true"/);
  assert.equal(ctx.field("new-token").value, TOKEN);
  assert.doesNotMatch(ctx.html + JSON.stringify(ctx.ui), new RegExp(TOKEN));
  ctx.click("cancel-credentials");
  assert.equal(ctx.field("new-token").value, "");
  assert.match(ctx.html, /Token ending in/);
});

const PASSWORD = " typed pass&word ";
const input = (ctx, id) => ctx.html.match(new RegExp("<input[^>]* id=\"" + id + "\"[^>]*>"))[0];
// setupLogin is setup with a login, and saveLogin what a user types and saves.
function setupLogin(options) {
  const ctx = setup("signed-in-login", options);
  ctx.saveLogin = (username, password) => {
    ctx.field("new-username").value = username;
    ctx.field("new-password").value = password;
    settings.on.submit["save-credentials"]({}, ctx);
    return settled();
  };
  // Nothing that was typed is in the page nor in ui, but the error may be.
  ctx.typed = () => /typed/.test(ctx.html + JSON.stringify(ctx.ui));
  return ctx;
}

test("a login shows its username, and no word about a token", () => {
  const ctx = setupLogin(), html = mainHTML(ctx.state, ctx.ui, "settings");
  assert.match(html, /<b title="Private Internet Access">Private Internet Access<\/b><span class="muted small" title="Signed in as p1234567">Signed in as p1234567<\/span>/);
  assert.match(html, />Update password<\/button>/);
  ctx.click("update-credentials");
  assert.doesNotMatch(html + ctx.html, /token/i);
  const evil = setup("signed-in-login", { change: { account: { sign: "login", username: '"><img src=x>' } } });
  evil.click("update-credentials");
  assert.doesNotMatch(evil.html, /<img/);
});

test("the password form has both fields, and sends the password as typed", async () => {
  const ctx = setupLogin();
  ctx.click("update-credentials");
  assert.doesNotMatch(ctx.html, /Signed in as|data-key="signout"| name=/);
  assert.match(input(ctx, "new-username"), /type="text" autocomplete="off".* value="p1234567"/);
  assert.match(input(ctx, "new-password"), /type="password" autocomplete="new-password".*aria-describedby="new-password-help"/);
  assert.doesNotMatch(input(ctx, "new-password"), / value=/);
  assert.ok(ctx.field("new-password").focused);

  let during = "";
  const render = ctx.render;
  ctx.render = () => { render(); during ||= ctx.html; };
  await ctx.saveLogin(" typed-name ", PASSWORD);
  assert.equal(during.match(/ readonly>/g).length, 2);
  assert.match(during, /data-live="polite">Checking your username and password</);
  assert.deepEqual(ctx.calls, [["signin", { provider: "pia", username: "typed-name", password: PASSWORD }]]);
  assert.equal(ctx.field("new-password").value, "");
  assert.match(ctx.html, /Signed in as/);
  assert.ok(!/typed/.test(during) && !ctx.typed());
});

test("the password form refuses an empty field and says which one", async () => {
  const ctx = setupLogin();
  ctx.click("update-credentials");
  for (const [name, password, missing] of [[" ", "", "username"], ["p1", "", "password"]]) {
    ctx.field("new-" + missing).focused = false;
    await ctx.saveLogin(name, password);
    assert.match(input(ctx, "new-" + missing), new RegExp("aria-describedby=\"new-" + missing + "-error[^>]*aria-invalid=\"true\""));
    assert.equal(ctx.html.match(/aria-invalid/g).length, 1);
    assert.ok(plain(ctx.html).includes("Enter your " + missing + "."));
    assert.ok(ctx.field("new-" + missing).focused);
    settings.on.input["new-" + missing]({}, ctx);
    assert.doesNotMatch(ctx.html, /aria-invalid|Enter your/);
  }
  assert.deepEqual(ctx.calls, []);
});

test("a refused password marks both fields, and the saved one stays in use", async () => {
  const ctx = setupLogin({ fail: failure("Refused.", "bad_credentials") });
  ctx.click("update-credentials");
  await ctx.saveLogin("typed-name", PASSWORD);
  assert.ok(plain(ctx.html).includes("Refused. Your current password is still in use."));
  for (const id of ["new-username", "new-password"]) assert.match(input(ctx, id), /aria-describedby="new-password-error[^>]*aria-invalid="true"/);
  assert.equal(ctx.field("new-password").value, PASSWORD);
  assert.ok(!ctx.typed());
  ctx.click("cancel-credentials");
  assert.equal(ctx.field("new-password").value, "");
  assert.match(ctx.html, /Signed in as/);

  const down = setupLogin({ fail: failure("No answer.", "provider_down") });
  down.click("update-credentials");
  await down.saveLogin("typed-name", PASSWORD);
  assert.match(down.html, /No answer\./);
  assert.doesNotMatch(down.html, /still in use|aria-invalid/);
  assert.match(input(down, "new-password"), /aria-describedby="new-password-error new-password-help"/);
});

test("a password that is refused later opens the form, and is not said to be in use", async () => {
  const status = { state: "error", reconnecting: false, code: "bad_credentials", error: "Refused." };
  const ctx = setupLogin({ change: { status }, fail: failure("Refused again.", "bad_credentials") });
  settings.enter(ctx);
  assert.ok(ctx.field("new-password").focused);
  await ctx.saveLogin("typed-name", PASSWORD);
  assert.match(ctx.html, /Refused again\./);
  assert.doesNotMatch(ctx.html, /still in use/);

  const lost = setupLogin({ change: { status, account: { sign: "login" } } }); // saved again by 0.5.0
  settings.enter(lost);
  assert.ok(lost.field("new-username").focused);
  assert.doesNotMatch(input(lost, "new-username"), / value=/);
});

const KEY = "typed-key-not-a-real-one";
// setupKey is setup with a private key, and saveKey what a user types and saves.
function setupKey(options, name = "signed-in-key") {
  const ctx = setup(name, options);
  ctx.saveKey = (value) => {
    ctx.field("new-key").value = value;
    settings.on.submit["save-credentials"]({}, ctx);
    return settled();
  };
  return ctx;
}

test("a private key: the card, then a form that sends the key and never shows it", async () => {
  const ctx = setupKey();
  assert.match(ctx.html, /<b title="Surfshark">Surfshark<\/b><span class="muted small" title="Signed in with a private key">Signed in with a private key<\/span>.*>Update key<\/button>/);
  ctx.click("update-credentials");
  assert.match(ctx.html, /<label for="new-key">New private key<\/label>/);
  assert.match(input(ctx, "new-key"), /type="password" autocomplete="new-password".*aria-describedby="key-help"/);
  assert.match(plain(ctx.html), /Your apps and location stay the same\. Where to create it: your Surfshark account ›/);
  assert.doesNotMatch(ctx.html, / name=| value=/);
  assert.ok(ctx.field("new-key").focused);

  await ctx.saveKey(" \n");
  assert.match(ctx.html, /id="key-error".*Paste your private key\./);
  assert.match(input(ctx, "new-key"), /aria-describedby="key-error key-help" aria-invalid="true"/);
  assert.deepEqual(ctx.calls, []);
  settings.on.input["new-key"]({}, ctx);
  assert.doesNotMatch(ctx.html, /Paste your private key\./);

  let during = "";
  const render = ctx.render;
  ctx.render = () => { render(); during ||= ctx.html; };
  await ctx.saveKey(` ${KEY}\n`);
  assert.match(during, /readonly>.*data-live="polite">Checking the new key</);
  assert.deepEqual(ctx.calls, [["signin", { provider: "surfshark", key: KEY }]]);
  assert.equal(ctx.field("new-key").value, "");
  assert.match(ctx.html, /Signed in with a private key/);
  assert.doesNotMatch(during + ctx.html + JSON.stringify(ctx.ui), new RegExp(KEY));
});

test("a private key of the wrong form is said under the field, and the current one stays in use", async () => {
  const wrong = "This is not a WireGuard private key. Check it, or create a new one at Surfshark.";
  const ctx = setupKey({ fail: failure(wrong, "invalid_key") });
  ctx.click("update-credentials");
  await ctx.saveKey(KEY);
  assert.ok(plain(ctx.html).includes(wrong + " Your current key is still in use."));
  assert.equal(ctx.field("new-key").value, KEY);
  assert.doesNotMatch(ctx.html + JSON.stringify(ctx.ui), new RegExp(KEY));
  ctx.click("cancel-credentials");
  assert.equal(ctx.field("new-key").value, "");
});

test("a private key that is missing opens the form, and is not said to be in use", async () => {
  for (const code of ["bad_credentials", "invalid_key"]) {
    const ctx = setupKey({ change: { status: { state: "error", code, error: "Missing." } }, fail: failure("Wrong.", "invalid_key") });
    settings.enter(ctx);
    assert.ok(ctx.field("new-key").focused, code);
    await ctx.saveKey(KEY);
    assert.match(ctx.html, /Wrong\./);
    assert.doesNotMatch(ctx.html, /still in use/);
  }
});

test("the file of a brand: its name, and Replace file sends the brand", async () => {
  const ctx = setup("signed-in-brand-file");
  assert.match(ctx.html, /<b title="Proton VPN">Proton VPN<\/b><span class="muted small" title="proton-nl\.conf">proton-nl\.conf<\/span>/);
  assert.doesNotMatch(ctx.html, /update-credentials/);
  await ctx.pick(file());
  await ctx.dialog.run();
  assert.deepEqual(ctx.calls, [["signin", { provider: "protonvpn", conf: CONF, confName: "office-nl.conf" }]]);
});

test("a kind of sign-in this window does not know has its name and Sign out", () => {
  const ctx = setup("signed-in-login", { change: { account: { sign: "later" }, status: { state: "error", code: "bad_credentials" } } });
  settings.enter(ctx);
  const account = ctx.html.match(/data-region="account">(.*?)<\/section>/)[1];
  assert.equal(plain(account), "AccountPrivate Internet AccessSign out");
  assert.doesNotMatch(account, /undefined|<form|update-credentials/);
});

test("a state of 0.5.0, without the kind of sign-in, is a token or a file", () => {
  for (const [name, account, saved] of [["connected", { provider: "nordvpn", tokenEnd: "3f9a" }, "Token ending in 3f9aUpdate token"], ["wireguard", { provider: "wireguard", fileName: "a.conf" }, "a.confReplace file"]]) {
    assert.ok(plain(setup(name, { change: { account } }).html).includes(saved), name);
  }
});

test("another failure does not speak about the old token", async () => {
  const ctx = setup("connected", { fail: failure("NordVPN received too many requests. Try again later.", "rate_limited") });
  ctx.click("update-credentials");
  await ctx.save(TOKEN);
  assert.match(ctx.html, /too many requests/);
  assert.doesNotMatch(ctx.html, /still in use/);
});

test("leaving the page during the check forgets the form", async () => {
  const ctx = setup("connected", { fail: failure("No.", "bad_credentials") });
  ctx.click("update-credentials");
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
  await ctx.pick(null);
  assert.equal(ctx.dialog, null);
  const input = await ctx.pick(file());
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
