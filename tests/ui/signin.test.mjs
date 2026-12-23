// Sign in: a test per state of design/signin.html, then what is sent and kept.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { afterEach, beforeEach, test } from "node:test";

import { mark } from "../../src/appvpn/ui/logos.js";
import { frameHTML, mainHTML } from "../../src/appvpn/ui/frame.js";
import { signin } from "../../src/appvpn/ui/signin.js";
import { readState } from "./states.mjs";

const TOKEN = "mock-token-not-a-real-one-0000", CONF = "[Interface]\nPrivateKey = mock-key\n";
const confFile = (size) => new File([size ? "x".repeat(size) : CONF], "office-fr.conf");
const { providers } = readState("signed-out"), known = (id) => providers.find((p) => p.id === id);
const html = (my, list = providers) => signin.render({ providers: list }, { signin: { ...signin.init(), ...my } });
const words = (h) => h.replace(/<[^>]*>/g, "|").replace(/\|+/g, "|");
const nord = (my) => html({ provider: known("nordvpn"), ...my });
const wg = (my) => html({ provider: known("wireguard"), ...my });
const tag = (h, id) => h.match(new RegExp(`<input[^>]* id="${id}"[^>]*>`))[0];

const tiles = (h) => [...h.matchAll(/<li>(.*?)<\/li>/g)].map((m) => m[1]);
const names = (h) => tiles(h).map((tile) => tile.match(/<b>(.*?)<\/b>/)[1]);

test("provider: a logo and a name by tile, and no sentence", () => {
  const h = html({});
  assert.match(words(h), /\|Step 1 of 2: provider\|Choose your VPN provider\|NordVPN\|WireGuard file\|Proton VPN\|, not available yet\|Soon\|Surfshark\|, not available yet\|Soon\|Private Internet Access\|, not available yet\|Soon\|$/);
  assert.match(h, /<h1 id="providers-title">.*<ul class="choices" role="list" aria-labelledby="providers-title">/);
  tiles(h).forEach((tile, i) => assert.ok(tile.includes(mark(providers[i].id, 40) + "<b>"), providers[i].id));
});

test("the tiles are those of the state, in its order", () => {
  const list = [known("pia"), { id: "mullvad", name: "Mullvad", sign: "token" }, known("nordvpn")];
  assert.deepEqual(names(html({}, list)), ["Private Internet Access", "Mullvad", "NordVPN"]);
  assert.deepEqual(names(html({})), providers.map((p) => p.name));
});

test("only a usable provider is a control", () => {
  const all = tiles(html({}));
  assert.deepEqual(all.map((tile) => tile.startsWith("<button")), [true, true, false, false, false]);
  for (const tile of all.slice(0, 2)) {
    assert.match(tile, /^<button type="button" class="choice" data-action="provider" data-id="(\w+)" data-key="provider-\1">.*<\/button>$/);
    assert.doesNotMatch(tile, /Soon|not available/);
  }
  for (const tile of all.slice(2)) {
    assert.match(tile, /^<div class="choice soon">.*<\/b><span class="sr">, not available yet<\/span><span class="when" aria-hidden="true">Soon<\/span><\/div>$/);
    assert.doesNotMatch(tile, /<button|<a |<input|disabled|tabindex|data-action|data-key|title=/);
  }
});

test("a provider that is soon is no control, even with a form for it", () => {
  assert.match(tiles(html({}, [{ ...known("nordvpn"), soon: true }]))[0], /^<div class="choice soon">/);
});

test("a provider the window has no form for is shown as not available", () => {
  for (const sign of ["key", "login", "constructor", undefined]) {
    const [tile] = tiles(html({}, [{ id: "protonvpn", name: "Proton VPN", sign }]));
    assert.match(tile, /^<div class="choice soon">.*not available yet/, sign);
  }
});

test("a provider without a logo has the letters of its name, which is escaped", () => {
  const [one, two, evil] = tiles(html({}, [{ id: "mullvad", name: "Mullvad", sign: "token" }, { id: "constructor", name: "new thing here", sign: "file" }, { id: '"><img src=x>', name: "<img src=x>", sign: "token" }]));
  assert.match(one, /<span class="mono" aria-hidden="true">M<\/span><b>Mullvad</);
  assert.match(two, /<span class="mono" aria-hidden="true">NT<\/span>/);
  assert.doesNotMatch(evil, /<img/);
  assert.doesNotMatch(html({ provider: { id: "x", name: "<img src=x>", sign: "token" } }), /<img/);
});

test("a long name is never cut, and the tiles do not stretch", () => {
  const css = readFileSync(new URL("../../src/appvpn/ui/app.css", import.meta.url), "utf8");
  const rules = [...css.matchAll(/^([^\n{}]*\.choices?\b[^{]*)\{([^}]*)\}/gm)].map((m) => [m[1].trim(), m[2]]);
  assert.ok(rules.length > 5);
  for (const [selector, rule] of rules) {
    if (!selector.endsWith(".mono")) assert.doesNotMatch(rule, /text-overflow|line-clamp|nowrap|overflow: hidden|[^-]height: \d|aspect-ratio|max-height|flex-grow/, selector);
  }
  assert.match(rules.find(([s]) => s === ".choice")[1], / width: 140px; min-height: 140px;/);
  assert.match(tiles(html({}, [{ id: "pia", name: "A Very Long Name Of A Provider", sign: "token" }]))[0], /<b>A Very Long Name Of A Provider<\/b>/);
});

test("step 2 is the one of what the provider asks for, with its name", () => {
  const token = html({ provider: { id: "mullvad", name: "Mullvad", sign: "token" } });
  assert.match(words(token), /\|Step 2 of 2: sign in\|M\|Mullvad\|Access token\|Sign in\|$/);
  assert.doesNotMatch(token, /Nord|aria-describedby/); // the path of the help is the one of NordVPN
  assert.match(html({ provider: { id: "mullvad", name: "Mullvad", sign: "token" }, error: "No." }), /aria-describedby="token-error" aria-invalid/);
  assert.match(words(html({ provider: { id: "other", name: "Other file", sign: "file" } })), /\|Step 2 of 2: file\|OF\|Other file\|Drop a \.conf file here\|/);
});

test("not-admin: the window has only the sentence", () => {
  const ui = { forbidden: true, signin: signin.init() }, h = frameHTML(null, ui, null) + mainHTML(null, ui, null);
  assert.match(words(h), /^\|App VPN\|Open App VPN from the FygoOS desktop, as an admin\.\|$/);
});

test("nord-empty: the help is linked to the field", () => {
  const h = nord();
  assert.match(words(h), /\|Step 2 of 2: sign in\|NordVPN\|Access token\|Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token\.\|Sign in\|$/);
  assert.match(tag(h, "token"), /type="password".*aria-describedby="token-help"/);
  assert.doesNotMatch(h, /aria-invalid|readonly|disabled/);
  assert.match(h, /<form [^>]*novalidate/);
});

test("nord-error-empty and nord-rejected: the error is linked and has an icon", () => {
  for (const error of ["Paste your access token.", "NordVPN did not accept this token. Check it or create a new one."]) {
    const h = nord({ error });
    assert.match(tag(h, "token"), /aria-describedby="token-error token-help" aria-invalid="true"/);
    assert.match(h, new RegExp(`id="token-error"[^>]*><svg.*</svg><span>${error}</span>`));
    assert.match(words(h), /\|Sign in\|$/);
  }
});

test("nord-checking: the field is read-only and the button waits", () => {
  const h = nord({ checking: new AbortController() });
  assert.match(tag(h, "token"), / readonly/);
  assert.match(h, /data-key="submit" disabled><span class="busy spin" aria-hidden="true"><\/span><span data-live="polite">Checking…</);
});

test("nord-unreachable: a notice and a button, no promise to try again", () => {
  const h = nord({ notice: "The request to NordVPN failed. Check the internet connection of your NAS." });
  assert.match(words(h), /\|The request to NordVPN failed\. Check the internet connection of your NAS\.\|Try again\|$/);
  assert.doesNotMatch(h, /aria-invalid|Trying again|data-until/);
});

test("wg-empty and wg-error-empty: the input is reachable by keyboard", () => {
  assert.match(words(wg()), /\|Step 2 of 2: file\|WireGuard file\|Drop a \.conf file here\|Choose file\|Your VPN provider gives you this file\. It stays on your NAS\.\|Use this file\|$/);
  assert.match(tag(wg(), "file"), /class="sr".*aria-describedby="file-help"/);
  assert.doesNotMatch(tag(wg(), "file"), /hidden|tabindex/);
  const h = wg({ error: "Choose a WireGuard file." });
  assert.match(tag(h, "file"), /aria-describedby="file-error file-help" aria-invalid="true"/);
  assert.match(words(h), /\|Choose a WireGuard file\.\|/);
});

test("wg-drag-over, wg-file-chosen, wg-invalid and wg-checking", () => {
  assert.match(wg({ over: true }), /class="drop over".*<b>Drop the file to add it<\/b><\/label>/);
  const file = confFile();
  assert.match(wg({ file }), /class="drop chosen".*office-fr\.conf<\/b><span class="btn">Replace file<\/span><\/label>/);
  const bad = wg({ file, error: "This file has no private key. Download it again from your provider." });
  assert.match(bad, /class="drop chosen".*aria-invalid="true".*This file has no private key\./);
  const checking = wg({ file, checking: new AbortController() });
  assert.match(tag(checking, "file"), / disabled/);
  assert.doesNotMatch(checking, /Replace file/);
  assert.match(words(checking), /\|Checking…\|$/);
});

test("the name of a file is escaped", () => {
  assert.doesNotMatch(wg({ file: new File([""], "<img src=x>.conf") }), /<img/);
});

// ---------- Actions ----------

let field, focused, sent, answer, ctx;
beforeEach(() => {
  [field, focused, sent] = [{ value: "" }, [], []];
  answer = () => Promise.resolve(readState("connected"));
  globalThis.document = {
    hasFocus: () => true,
    querySelector: (s) => Object.assign(s.includes("token") ? field : {}, { focus: () => focused.push(s.match(/"(.*)"/)[1]) })
  };
  ctx = {
    state: readState("signed-out"), ui: { signin: signin.init() }, pages: [], shown: "", refreshed: 0,
    render() { this.shown += signin.render(this.state, this.ui); },
    async refresh() { this.refreshed++; },
    go(id) { this.pages.push(id); },
    request(path, body, { abort }) {
      sent.push([path, body]);
      return Promise.race([answer(), new Promise((_, no) => abort.signal.addEventListener("abort", () => no(new Error("aborted"))))]);
    }
  };
});
afterEach(() => { delete globalThis.document; });

const pick = (id) => signin.on.click.provider({ dataset: { id } }, ctx);
const submit = () => signin.on.submit.signin({}, ctx);
const chooseFiles = (...files) => signin.on.change.file({ files, value: "x" }, ctx);
const refuse = (message, code) => { answer = () => Promise.reject(Object.assign(new Error(message), { code })); };

test("the field has the focus when its step opens and after an error", async () => {
  pick("nordvpn");
  await submit();
  assert.deepEqual(focused, ["token", "token"]);
  assert.equal(ctx.ui.signin.error, "Paste your access token.");
  assert.deepEqual(sent, []);
  signin.on.click.back({}, ctx);
  pick("wireguard");
  await submit();
  assert.deepEqual(focused.slice(2), ["provider-nordvpn", "file", "file"]);
  assert.equal(ctx.ui.signin.error, "Choose a WireGuard file.");
});

test("a tile that is not usable, or not there, opens nothing", () => {
  ctx.state.providers.push({ id: "later", name: "Later", sign: "login" });
  for (const id of ["protonvpn", "later", "unknown"]) pick(id);
  assert.equal(ctx.ui.signin.provider, null);
  assert.deepEqual([focused, ctx.shown], [[], ""]);
});

test("a sign-in from another window meanwhile breaks nothing", async () => {
  pick("nordvpn");
  field.value = TOKEN;
  const done = submit();
  ctx.state = readState("connected"); // without the list of providers
  await done;
  assert.deepEqual(ctx.pages, ["overview"]);
  assert.deepEqual(ctx.ui.signin, signin.init());
});

test("what is sent follows what the provider asks for", async () => {
  ctx.state.providers = [{ id: "mullvad", name: "Mullvad", sign: "token" }, { id: "other", name: "Other file", sign: "file" }];
  pick("mullvad");
  field.value = TOKEN;
  await submit();
  signin.enter(ctx);
  pick("other");
  chooseFiles(confFile());
  await submit();
  assert.deepEqual(sent.map(([, body]) => body), [{ provider: "mullvad", token: TOKEN }, { provider: "other", conf: CONF, confName: "office-fr.conf" }]);
});

test("the token is trimmed, sent, cleared, and never in ui nor in the HTML", async () => {
  pick("nordvpn");
  field.value = ` ${TOKEN}\n`;
  const done = submit();
  submit(); // a second Enter
  assert.doesNotMatch(JSON.stringify(ctx.ui), new RegExp(TOKEN));
  await done;
  assert.deepEqual(sent, [["signin", { provider: "nordvpn", token: TOKEN }]]);
  assert.equal(field.value, "");
  assert.deepEqual(ctx.pages, ["overview"]);
  assert.doesNotMatch(ctx.shown, new RegExp(TOKEN));
});

test("a refused token stays in the field, and typing clears the error", async () => {
  pick("nordvpn");
  field.value = TOKEN;
  refuse("NordVPN did not accept this token. Check it or create a new one.", "bad_credentials");
  await submit();
  assert.equal(field.value, TOKEN);
  assert.match(ctx.ui.signin.error, /did not accept this token/);
  assert.equal(focused.at(-1), "token");
  signin.on.input.token(field, ctx);
  assert.equal(ctx.ui.signin.error, "");
});

test("an error that is not about the token is a notice, and nothing is sent again", async () => {
  for (const code of ["provider_down", "rate_limited", ""]) {
    pick("nordvpn");
    field.value = TOKEN;
    refuse("The sentence.", code);
    await submit();
    assert.equal(ctx.ui.signin.notice, "The sentence.", code);
    assert.equal(ctx.ui.signin.error, "");
  }
  assert.equal(sent.length, 3);
});

test("Back clears the token and drops the request", async () => {
  pick("nordvpn");
  field.value = TOKEN;
  answer = () => new Promise(() => {});
  const done = submit();
  signin.on.click.back({}, ctx);
  await done;
  assert.equal(field.value, "");
  assert.deepEqual(ctx.ui.signin, signin.init());
  assert.deepEqual(ctx.pages, []);
  assert.equal(ctx.refreshed, 1);
});

test("the file is sent with its name, and its content is not kept", async () => {
  pick("wireguard");
  chooseFiles(confFile());
  assert.equal(ctx.ui.signin.file.name, "office-fr.conf");
  refuse("This file has no private key. Download it again from your provider.", "invalid_file");
  await submit();
  assert.deepEqual(sent, [["signin", { provider: "wireguard", conf: CONF, confName: "office-fr.conf" }]]);
  assert.match(ctx.ui.signin.error, /no private key/);
  assert.doesNotMatch(ctx.shown + JSON.stringify(ctx.ui), /mock-key/);
});

test("what is wrong with the file is said under it, with the sentence of the server", async () => {
  for (const code of ["invalid_file", "file_too_large", "file_no_endpoint", "file_many_peers"]) {
    pick("wireguard");
    chooseFiles(confFile());
    refuse("From the server.", code);
    await submit();
    assert.equal(ctx.ui.signin.error, "From the server.", code);
    assert.equal(ctx.ui.signin.notice, "");
  }
});

test("a file that is too large or can't be read is not sent", async () => {
  pick("wireguard");
  chooseFiles(confFile(32769));
  assert.match(ctx.ui.signin.error, /too large/);
  await submit();
  assert.match(ctx.ui.signin.error, /too large/);
  chooseFiles({ name: "folder", size: 0, text: () => Promise.reject(new Error("no")) });
  assert.equal(ctx.ui.signin.error, "");
  await submit();
  assert.equal(ctx.ui.signin.error, "This file could not be read. Choose it again.");
  assert.deepEqual(sent, []);
});

test("only one file is taken, dropped or chosen", () => {
  pick("wireguard");
  const zone = { contains: (el) => el === "inside" }, on = signin.on;
  on.dragover.drop(zone, ctx, { dataTransfer: { types: ["text/plain"] } });
  assert.equal(ctx.ui.signin.over, false);
  on.dragover.drop(zone, ctx, { dataTransfer: { types: ["Files"] } });
  on.dragleave.drop(zone, ctx, { relatedTarget: "inside" });
  assert.equal(ctx.ui.signin.over, true);
  on.dragleave.drop(zone, ctx, { relatedTarget: null });
  assert.equal(ctx.ui.signin.over, false);
  on.drop.drop(zone, ctx, { dataTransfer: { files: [confFile(), confFile()] } });
  assert.equal(ctx.ui.signin.file, null);
  assert.equal(ctx.ui.signin.error, "You dropped several files. Drop only one.");
  on.drop.drop(zone, ctx, { dataTransfer: { files: [confFile()] } });
  assert.equal(ctx.ui.signin.file.name, "office-fr.conf");
  assert.equal(ctx.ui.signin.error, "");
});

test("a sign-out from another window opens step 1 again, at once", async () => {
  pick("nordvpn");
  assert.match(ctx.shown, /Step 2 of 2/);
  ctx.shown = "";
  signin.enter(ctx); // signed in, then out, from another window
  assert.match(ctx.shown, /Step 1 of 2: provider/);
  assert.doesNotMatch(ctx.shown, /Step 2 of 2/);
  // What was on the page a moment ago does nothing any more.
  await submit();
  signin.on.click.back({}, ctx);
  assert.deepEqual(sent, []);
  assert.deepEqual(ctx.ui.signin, signin.init());
});

test("a state without choices says so, with a button, instead of a bare title", () => {
  for (const list of [undefined, null, [], {}]) {
    const h = signin.render({ providers: list }, { signin: signin.init() });
    assert.match(words(h), /\|Choose your VPN provider\|App VPN did not understand this request\. Reload the window, then try again\.\|Try again\|$/);
    assert.match(h, /data-action="retry"/);
    assert.doesNotMatch(h, /<ul/);
    ctx.state = { ...ctx.state, providers: list };
    pick("nordvpn");
    assert.equal(ctx.ui.signin.provider, null);
  }
  const stale = signin.render({}, { stale: true, signin: signin.init() });
  assert.doesNotMatch(stale, /data-action="retry"/); // it is in the notice under the header
});
