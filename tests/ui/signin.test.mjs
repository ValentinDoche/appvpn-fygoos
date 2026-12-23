// Sign in: a test per state of design/signin.html, then what is sent and kept.
import assert from "node:assert/strict";
import { afterEach, beforeEach, test } from "node:test";

import { frameHTML, mainHTML } from "../../src/appvpn/ui/frame.js";
import { signin } from "../../src/appvpn/ui/signin.js";
import { readState } from "./states.mjs";

const TOKEN = "mock-token-not-a-real-one-0000", CONF = "[Interface]\nPrivateKey = mock-key\n";
const confFile = (size) => new File([size ? "x".repeat(size) : CONF], "office-fr.conf");
const html = (my) => signin.render({}, { signin: { ...signin.init(), ...my } });
const words = (h) => h.replace(/<[^>]*>/g, "|").replace(/\|+/g, "|");
const nord = (my) => html({ provider: "nordvpn", ...my });
const wg = (my) => html({ provider: "wireguard", ...my });
const tag = (h, id) => h.match(new RegExp(`<input[^>]* id="${id}"[^>]*>`))[0];

test("provider: two cards with their help, nothing coming soon", () => {
  const h = html({});
  assert.equal(h.match(/class="choice"/g).length, 2);
  assert.match(words(h), /\|Step 1 of 2: provider\|Choose your VPN provider\|N\|NordVPN\|Sign in with an access token from your Nord Account\.\|WG\|WireGuard file\|Works with any provider that gives you a WireGuard \.conf file\.\|$/);
});

test("not-admin: the window has only the sentence", () => {
  const ui = { forbidden: true, signin: signin.init() }, h = frameHTML(null, ui, null) + mainHTML(null, ui, null);
  assert.match(words(h), /^\|App VPN\|Open App VPN from the FygoOS desktop, as an admin\.\|$/);
});

test("nord-empty: the help is linked to the field", () => {
  const h = nord();
  assert.match(words(h), /\|Step 2 of 2: sign in\|N\|NordVPN\|Access token\|Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token\.\|Sign in\|$/);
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
  const h = nord({ notice: "Can't reach NordVPN. Check the internet connection of your NAS." });
  assert.match(words(h), /\|Can&#39;t reach NordVPN\. Check the internet connection of your NAS\.\|Try again\|$/);
  assert.doesNotMatch(h, /aria-invalid|Trying again|data-until/);
});

test("wg-empty and wg-error-empty: the input is reachable by keyboard", () => {
  assert.match(words(wg()), /\|Step 2 of 2: file\|WG\|WireGuard file\|Drop a \.conf file here\|Choose file\|Your VPN provider gives you this file\. It stays on your NAS\.\|Use this file\|$/);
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

test("a code with one sentence does not need the one of the server", async () => {
  for (const [code, text] of [["file_too_large", "This file is too large for a WireGuard file. Choose another one."],
    ["file_no_endpoint", "This file has no server address. Download it again from your provider."],
    ["file_many_peers", "This file has more than one server. Use a file with one server."]]) {
    pick("wireguard");
    chooseFiles(confFile());
    refuse("Raw.", code);
    await submit();
    assert.equal(ctx.ui.signin.error, text);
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
  assert.equal(ctx.ui.signin.error, "Choose a WireGuard file.");
  on.drop.drop(zone, ctx, { dataTransfer: { files: [confFile()] } });
  assert.equal(ctx.ui.signin.file.name, "office-fr.conf");
  assert.equal(ctx.ui.signin.error, "");
});
