// An OpenVPN file with a username and password (sign "file_login"): the choice
// "OpenVPN file", ExpressVPN and CyberGhost, on every page.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { afterEach, beforeEach, test } from "node:test";

import { createStore } from "../../src/appvpn/ui/core.js";
import { dialogHTML, replaceFile, replaceFileDialog, signOutDialog } from "../../src/appvpn/ui/dialog.js";
import { PAGES, mainHTML } from "../../src/appvpn/ui/frame.js";
import { settings } from "../../src/appvpn/ui/settings.js";
import { signin } from "../../src/appvpn/ui/signin.js";
import { readState } from "./states.mjs";

const COPY = readFileSync(new URL("../../design/COPY.md", import.meta.url), "utf8");
const CONF = "client\nremote vpn.example.com 1194\n<key>\nmock-key\n</key>\n";
const LOGIN = { username: "typed-user", password: "  typed pass&word " };
const { providers } = readState("signed-out-nine"), known = (id) => providers.find((p) => p.id === id);
const BRANDS = ["expressvpn", "cyberghost"], ALL = [...BRANDS, "openvpn"];

const words = (h) => h.replace(/<svg.*?<\/svg>/g, "").replace(/<[^>]*>/g, "|").replace(/\|+/g, "|").replace(/&#39;/g, "'");
const tag = (h, id) => h.match(new RegExp(`<input[^>]* id="${id}"[^>]*>`))[0];
const ovpn = (size) => new File([size ? "x".repeat(size) : CONF], "office-nl.ovpn");
const form = (id, my) => signin.render({ providers }, { signin: { ...signin.init(), provider: known(id), ...my } });
const failure = (message, code) => Object.assign(new Error(message), { code });

function page(name, id, change = {}, mine = {}) {
  const { ui } = createStore({ fetch() {}, changed() {} });
  for (const p of Object.keys(PAGES)) ui[p] = PAGES[p].init();
  Object.assign(ui[id], mine);
  return mainHTML({ ...readState(name), ...change }, ui, id);
}

let fields, focused, sent, answer, ctx;
beforeEach(() => {
  [fields, focused, sent] = [{}, [], []];
  answer = () => Promise.resolve();
  globalThis.document = {
    hasFocus: () => true, activeElement: null,
    querySelector(s) {
      const key = s.match(/"(.*)"/)[1];
      return fields[key] ??= { value: "", focus: () => focused.push(key) };
    }
  };
  ctx = {
    state: readState("signed-out-nine"), ui: { signin: signin.init(), settings: settings.init() }, pages: [], shown: "",
    render() { this.shown += this.state.signedIn ? settings.render(this.state, this.ui) : signin.render(this.state, this.ui); },
    async refresh() {},
    go(id) { this.pages.push(id); },
    request(path, body) { sent.push([path, body]); return answer(); },
    send(path, body) { sent.push([path, body]); return answer(); }
  };
});
afterEach(() => { delete globalThis.document; });

const pick = (id) => { signin.on.click.provider({ dataset: { id } }, ctx); };
const choose = (...files) => signin.on.change.file({ files, value: "x" }, ctx);
const submit = () => signin.on.submit.signin({}, ctx);
function type(username, password, prefix = "") {
  document.querySelector(`"${prefix}username"`).value = username;
  document.querySelector(`"${prefix}password"`).value = password;
}
const kept = () => /typed|mock-key|vpn\.example/.test(ctx.shown + JSON.stringify(ctx.ui));

// ---------- Sign in ----------

test("six, eight or nine tiles: those of the server, in its order, all usable", () => {
  for (const [name, n] of [["signed-out-providers", 6], ["signed-out-eight", 8], ["signed-out-nine", 9]]) {
    const state = readState(name), h = signin.render(state, { signin: signin.init() });
    assert.deepEqual([...h.matchAll(/<button type="button" class="choice"[^>]*data-id="(\w+)"/g)].map((m) => m[1]), state.providers.map((p) => p.id));
    assert.equal(h.match(/<li>/g).length, n);
    assert.doesNotMatch(h, /not available yet/);
  }
});

test("the form has a file, then a username and a password, with the rules of the other secrets", () => {
  for (const id of ALL) {
    const h = form(id);
    assert.match(words(h), /Drop a \.ovpn file here\|Choose files\|.*\|Username.*\|Password.*\|Use this file\|$/);
    assert.match(tag(h, "file"), /accept="\.ovpn,\.crt,\.cer,\.pem,\.key" multiple .*aria-describedby="file-help"/);
    assert.match(tag(h, "username"), /type="text" autocomplete="off".*aria-describedby="username-help"/);
    assert.match(tag(h, "password"), /type="password" autocomplete="new-password".*aria-describedby="password-help"/);
    assert.doesNotMatch(h, / name=| value=|WireGuard|It also opens/);
    assert.equal(/\(optional\)/.test(h), id === "openvpn", id);
  }
});

test("each brand has its own help, and the path only where its own page gives it", () => {
  assert.match(words(form("expressvpn")), /Advanced setup › Manual configuration\. Each file is for one location\..*Not the ones of your ExpressVPN account\./);
  assert.match(words(form("cyberghost")), /\|CyberGhost gives you this file\. If the download is a ZIP file, extract it first, then add all its files together\. They stay on your NAS\.\|/);
  assert.doesNotMatch(form("cyberghost"), /›/);
  assert.match(words(form("openvpn")), /\|Only if your VPN provider gave you a username and password for this file\.\|/);
});

test("the texts of the form are those of COPY.md", () => {
  for (const id of ALL) {
    for (const h of [form(id), form(id, { checking: new AbortController(), files: [ovpn()] }), form(id, { over: true })]) {
      for (const text of words(h).split("|")) {
        if (text && !["App VPN", "office-nl.ovpn"].includes(text)) assert.ok(COPY.includes(`| ${text} |`), `"${text}" is not in COPY.md`);
      }
    }
  }
});

test("an OpenVPN file alone is enough for the choice OpenVPN file", async () => {
  pick("openvpn");
  await choose(ovpn());
  await submit();
  assert.deepEqual(sent, [["signin", { provider: "openvpn", file: CONF, fileName: "office-nl.ovpn" }]]);
  assert.deepEqual(ctx.pages, ["overview"]);
});

test("the username and password go with the file, are cleared, and are never in ui nor in the HTML", async () => {
  for (const id of ALL) {
    sent = [];
    ctx.ui.signin = signin.init();
    pick(id);
    await choose(ovpn());
    type(` ${LOGIN.username}\n`, LOGIN.password);
    const done = submit();
    submit(); // a second Enter
    assert.ok(!kept(), id);
    await done;
    assert.deepEqual(sent, [["signin", { provider: id, ...LOGIN, file: CONF, fileName: "office-nl.ovpn" }]]);
    assert.deepEqual([fields.username.value, fields.password.value], ["", ""]);
    assert.ok(!kept(), id);
  }
});

test("Back clears what was typed", () => {
  pick("expressvpn");
  type(...Object.values(LOGIN));
  signin.on.click.back({}, ctx);
  assert.deepEqual([fields.username.value, fields.password.value], ["", ""]);
});

test("what is missing is said under its field: the file first, then the login of a brand", async () => {
  for (const id of ALL) {
    pick(id);
    assert.equal(focused.at(-1), "file");
    type("", "");
    await submit();
    assert.deepEqual([ctx.ui.signin.error, ctx.ui.signin.at, focused.at(-1)], ["Choose an OpenVPN file.", "file", "file"]);
    await choose(ovpn());
    assert.deepEqual([ctx.ui.signin.error, ctx.ui.signin.at], ["", ""]);
    // Half a login is a mistake, even where it is optional.
    const cases = [["typed-user", "", "password"], [" ", "typed", "username"], ...(id === "openvpn" ? [] : [["", "", "username"]])];
    for (const [username, password, at] of cases) {
      type(username, password);
      await submit();
      assert.deepEqual([ctx.ui.signin.error, ctx.ui.signin.at, focused.at(-1)], [`Enter your ${at}.`, at, at], id);
    }
    ctx.ui.signin = signin.init();
  }
  assert.deepEqual(sent, []);
});

test("a refused file: the sentence of the server under the drop zone, and typing keeps it", async () => {
  const sentence = 'This file uses something outside of itself ("ca ca.crt"), which App VPN can\'t use.';
  for (const code of ["invalid_file", "file_too_large", "file_no_endpoint"]) {
    pick("cyberghost");
    await choose(ovpn());
    type(...Object.values(LOGIN));
    answer = () => Promise.reject(failure(sentence, code));
    await submit();
    assert.deepEqual([ctx.ui.signin.error, ctx.ui.signin.at, focused.at(-1)], [sentence, "file", "file"]);
    signin.on.input.password({}, ctx);
    const h = signin.render(ctx.state, ctx.ui);
    assert.match(h.match(/data-region="file-error">.*?<\/div>/)[0], /This file uses something outside/);
    assert.equal(h.match(/class="error"/g).length, 1);
    assert.match(tag(h, "file"), /aria-describedby="file-error file-name-0 file-help" aria-invalid="true"/);
    assert.doesNotMatch(tag(h, "username") + tag(h, "password"), /aria-invalid/);
    assert.deepEqual([fields.username.value, fields.password.value], Object.values(LOGIN)); // nothing to type again
    ctx.ui.signin = signin.init();
  }
});

test("a login refused, or needed by the file: under the fields, and the file stays chosen", async () => {
  for (const [code, username, focus] of [["bad_credentials", "typed-user", "password"], ["login_needed", "", "username"]]) {
    pick("openvpn");
    await choose(ovpn());
    type(username, username && "typed");
    answer = () => Promise.reject(failure("The sentence.", code));
    await submit();
    assert.deepEqual([ctx.ui.signin.error, ctx.ui.signin.at, focused.at(-1)], ["The sentence.", "both", focus]);
    const h = signin.render(ctx.state, ctx.ui);
    assert.match(h, /class="drop chosen more".*<li>.*office-nl\.ovpn/);
    assert.doesNotMatch(tag(h, "file"), /aria-invalid/);
    for (const id of ["username", "password"]) assert.match(tag(h, id), /password-error.* aria-invalid="true"/);
    signin.on.input.username({}, ctx);
    assert.equal(ctx.ui.signin.error, "");
    ctx.ui.signin = signin.init();
  }
});

test("a file of 64 KB is sent, a larger one is not", async () => {
  pick("openvpn");
  await choose(ovpn(65536));
  assert.equal(ctx.ui.signin.error, "");
  await submit();
  assert.equal(sent.length, 1);
  ctx.ui.signin = signin.init();
  pick("openvpn");
  await choose(ovpn(65537));
  assert.equal(ctx.ui.signin.error, "This file is too large for an OpenVPN file. Choose another one.");
  await submit();
  assert.equal(sent.length, 1);
  assert.equal(ctx.ui.signin.at, "file");
});

// ---------- The files that a .ovpn file names ----------

const SECRET = "-----BEGIN PRIVATE KEY-----mock-key";
const other = (name, size) => new File([size ? "x".repeat(size) : SECRET + name], name);
const listed = () => [...signin.render(ctx.state, ctx.ui).matchAll(/data-action="remove-file"[^>]* aria-label="Remove ([^"]*)"/g)].map((m) => m[1]);
const remove = (name) => signin.on.click["remove-file"]({ dataset: { name } }, ctx);
const error = () => [ctx.ui.signin.error, ctx.ui.signin.at];
const three = () => [other("ca.crt"), ovpn(), other("client.key")];

test("a .ovpn file and its files are sent together, in any order, and nothing of them is kept", async () => {
  for (const id of ALL) {
    sent = [];
    ctx.ui.signin = signin.init();
    ctx.shown = "";
    pick(id);
    await choose(...three());
    assert.deepEqual(listed(), ["ca.crt", "office-nl.ovpn", "client.key"]);
    type(...Object.values(LOGIN));
    const done = submit();
    assert.deepEqual(listed(), [], "nothing can be removed while checking");
    await done;
    assert.deepEqual(sent, [["signin", { provider: id, ...LOGIN, file: CONF, fileName: "office-nl.ovpn",
      extra: [{ name: "ca.crt", text: SECRET + "ca.crt" }, { name: "client.key", text: SECRET + "client.key" }] }]]);
    assert.deepEqual(ctx.ui.signin.files, []); // the state still says signed out here
    assert.ok(!kept() && !/BEGIN/.test(ctx.shown + JSON.stringify(ctx.ui)), id);
  }
});

test("files can be dropped, added in several times, replaced by one of the same name, and removed", async () => {
  pick("cyberghost");
  await signin.on.drop.drop({}, ctx, { dataTransfer: { files: [other("ca.crt"), other("client.key")] } });
  assert.deepEqual(error(), ["", ""]); // the .ovpn file may come next
  await choose(ovpn());
  const again = other("CA.crt");
  await choose(again);
  assert.deepEqual(listed(), ["client.key", "office-nl.ovpn", "CA.crt"]);
  assert.equal(ctx.ui.signin.files.at(-1), again);
  remove("client.key");
  assert.deepEqual(listed(), ["office-nl.ovpn", "CA.crt"]);
  assert.equal(focused.at(-1), "file");
  ctx.ui.signin.checking = new AbortController();
  remove("CA.crt");
  assert.equal(ctx.ui.signin.files.length, 2);
});

test("exactly one .ovpn file: the error is under the zone, and removing one clears it", async () => {
  pick("openvpn");
  await choose(other("ca.crt"));
  await submit();
  assert.deepEqual(error(), ["Choose the .ovpn file too.", "file"]);
  await choose(ovpn(), new File([CONF], "office-fr.OVPN"));
  assert.deepEqual(error(), ["Choose only one .ovpn file.", "file"]);
  await submit();
  assert.deepEqual(sent, []);
  assert.match(signin.render(ctx.state, ctx.ui).match(/data-region="file-error">.*?<\/div>/)[0], /Choose only one/);
  remove("office-fr.OVPN");
  assert.deepEqual(error(), ["", ""]);
  await submit();
  assert.equal(sent[0][1].extra.length, 1);
});

test("4 other files at most, of 64 KB each", async () => {
  pick("openvpn");
  await choose(ovpn(), ...["1", "2", "3", "4"].map((n) => other(n + ".pem")));
  assert.deepEqual(error(), ["", ""]);
  await choose(other("5.pem"));
  assert.deepEqual(error(), ["Choose 4 files at most with the .ovpn file.", "file"]);
  await submit();
  remove("5.pem");
  remove("4.pem");
  await choose(other("<b>.key", 65537));
  assert.deepEqual(error(), ["<b>.key is too large. A certificate or key file has 64 KB at most.", "file"]);
  assert.doesNotMatch(signin.render(ctx.state, ctx.ui), /<b>\.key/);
  await submit();
  assert.deepEqual(sent, []);
  remove("<b>.key");
  await choose(other("ta.key", 65536));
  await submit();
  assert.equal(sent.length, 1);
});

test("a file that can't be read is named, and nothing is sent", async () => {
  pick("openvpn");
  await choose(ovpn(), { name: "ca.crt", size: 0, text: () => Promise.reject(new Error("no")) });
  await submit();
  assert.deepEqual(error(), ["ca.crt could not be read. Choose it again.", "file"]);
  assert.deepEqual(sent, []);
});

test("a missing file, said by the server: under the zone, the list stays, and adding it is enough", async () => {
  pick("cyberghost");
  await choose(ovpn(), other("ca.crt"));
  type(...Object.values(LOGIN));
  answer = () => Promise.reject(failure('This file needs "client.key". Add it with the .ovpn file.', "invalid_file"));
  await submit();
  assert.deepEqual(error(), ['This file needs "client.key". Add it with the .ovpn file.', "file"]);
  assert.deepEqual(listed(), ["office-nl.ovpn", "ca.crt"]);
  assert.ok(!/BEGIN|typed/.test(ctx.shown + JSON.stringify(ctx.ui)));
  await choose(other("client.key"));
  assert.deepEqual(error(), ["", ""]);
  answer = () => Promise.resolve();
  await submit();
  assert.deepEqual(sent[1][1].extra.map((f) => f.name), ["ca.crt", "client.key"]);
  assert.deepEqual([sent[1][1].username, sent[1][1].password], Object.values(LOGIN));
});

test("Replace file takes the same files, and says at once when they can't be used", async () => {
  let run, content;
  ctx.state = readState("signed-in-openvpn-login");
  ctx.confirm = (c, act) => { [content, run] = [c, act]; };
  const input = { files: three(), value: "x" };
  await settings.on.change["replace-file"](input, ctx);
  assert.equal(input.value, "");
  assert.match(words(content(ctx.state).body), /with \|office-nl\.ovpn\| and .*\|Files that come with it: \|ca\.crt, client\.key\|/);
  await run();
  assert.deepEqual(sent[0][1].extra.map((f) => f.name), ["ca.crt", "client.key"]);
  assert.equal(sent[0][1].fileName, "office-nl.ovpn");

  for (const [files, why] of [[[other("ca.crt")], "Choose the .ovpn file too."], [[ovpn(), new File([""], "b.ovpn")], "Choose only one .ovpn file."], [[ovpn(65537)], "This file is too large for an OpenVPN file. Choose another one."]]) {
    await settings.on.change["replace-file"]({ files }, ctx);
    const h = dialogHTML(content(ctx.state));
    assert.ok(words(h).includes(`|Nothing has changed. Choose the .ovpn file again, with the files that came with it.|${why}|`), why);
    assert.match(h, /data-key="dialog-ok" disabled/);
  }
  assert.equal(sent.length, 1);
});

// ---------- ZIP and unexpected files, and what screen readers hear ----------

const ZIP = "This is a ZIP file. Extract it, then choose the files inside.";
const UNEXPECTED = (name) => `${name} can't be used here. Choose a .ovpn file, and its .crt, .cer, .pem or .key files if it has some.`;
const zip = (name) => new File([new Uint8Array([0x50, 0x4b, 3, 4, 20, 0])], name);
const chosen = () => ctx.ui.signin.files.map((f) => f.name);

test("a ZIP file, by its name or its first bytes, has its own sentence and is not added", async () => {
  for (const id of ["wireguard", ...ALL]) {
    for (const file of [new File(["x"], "Files.ZIP"), zip("nl.ovpn"), zip("nl.conf"), new File([new Uint8Array([0x50, 0x4b, 5, 6])], "ca.crt")]) {
      ctx.ui.signin = signin.init();
      pick(id);
      await choose(file);
      assert.deepEqual([...error(), chosen()], [ZIP, "file", []], `${id}, ${file.name}`);
    }
  }
  const good = ovpn();
  await choose(good);
  assert.deepEqual([...error(), chosen()], ["", "", ["office-nl.ovpn"]]);
  await choose(zip("more.zip"), other("ca.crt"));
  assert.deepEqual([...error(), chosen()], [ZIP, "file", ["office-nl.ovpn", "ca.crt"]]);
  await choose(new File(["PK is a word"], "client.key"));
  assert.deepEqual([...error(), chosen()], ["", "", ["office-nl.ovpn", "ca.crt", "client.key"]]);
});

test("a file of another kind says which ones are expected, and is not added", async () => {
  for (const name of ["office.conf", "readme.txt", "noend", "<b>.pdf"]) {
    ctx.ui.signin = signin.init();
    pick("cyberghost");
    await choose(other(name));
    assert.deepEqual([...error(), chosen()], [UNEXPECTED(name), "file", []]);
    assert.doesNotMatch(signin.render(ctx.state, ctx.ui), /<b>\.pdf/);
  }
  // A .ovpn file may name its certificates and keys as it wants, a .conf file is the one of WireGuard.
  await choose(other("static.txt"), other("office.CONF"), ovpn());
  assert.deepEqual([...error(), chosen()], [UNEXPECTED("office.CONF"), "file", ["static.txt", "office-nl.ovpn"]]);
  await choose(other("secret"));
  assert.deepEqual([...error(), chosen()], ["", "", ["static.txt", "office-nl.ovpn", "secret"]]);
});

test("files that are read after Back, or once the sign-in has started, change nothing", async () => {
  pick("openvpn");
  let done = choose(ovpn());
  signin.on.click.back({}, ctx);
  await done;
  assert.deepEqual(ctx.ui.signin, signin.init());
  pick("openvpn");
  done = choose(ovpn());
  ctx.ui.signin.checking = new AbortController();
  await done;
  assert.deepEqual(chosen(), []);
});

test("a file added or removed is said politely, and the control has the names of the list", async () => {
  const said = () => signin.render(ctx.state, ctx.ui).match(/data-region="said">(?:<p data-live="polite">(.*?)<\/p>)?<\/div>/)[1];
  pick("cyberghost");
  assert.equal(said(), undefined);
  await choose(zip("a.zip"));
  assert.equal(said(), undefined);
  await choose(ovpn());
  assert.equal(said(), "1 file chosen");
  await choose(other("ca.crt"));
  assert.equal(said(), "2 files chosen");
  const h = signin.render(ctx.state, ctx.ui);
  assert.match(tag(h, "file"), /aria-describedby="file-name-0 file-name-1 file-help"/);
  assert.deepEqual([...h.matchAll(/id="file-name-\d"[^>]*>([^<]*)</g)].map((m) => m[1]), ["office-nl.ovpn", "ca.crt"]);
  remove("ca.crt");
  assert.equal(said(), "1 file chosen");
  remove("office-nl.ovpn");
  assert.equal(said(), "No file chosen");
  assert.match(tag(signin.render(ctx.state, ctx.ui), "file"), /aria-describedby="file-help"/);

  ctx.ui.signin = signin.init();
  pick("wireguard");
  await choose(new File(["x"], "a.conf"));
  assert.equal(said(), "1 file chosen");
  await choose(new File(["x"], "a.conf"), new File(["x"], "b.conf"));
  assert.equal(said(), "No file chosen");
});

test("Replace file: a ZIP or unexpected file, and a file that the server refuses, leave only Cancel", async () => {
  let run, content;
  ctx.confirm = (c, act) => { [content, run] = [c, act]; };
  const shown = () => dialogHTML(content(ctx.state));
  const again = "Nothing has changed. Choose the .ovpn file again, with the files that came with it.";
  for (const [name, files, body, why] of [
    ["signed-in-openvpn-login", [zip("a.zip")], again, ZIP], ["signed-in-openvpn-login", [ovpn(), other("a.conf")], again, UNEXPECTED("a.conf")],
    ["signed-in-brand-file", [zip("a.conf")], "Nothing has changed.", ZIP]]) {
    ctx.state = readState(name);
    await replaceFile(ctx, files);
    assert.ok(words(shown()).includes(`|${body}|${why}|`), why);
    assert.match(shown(), /data-key="dialog-ok" disabled/);
  }
  ctx.state = readState("signed-in-openvpn-login");
  await replaceFile(ctx, [ovpn()]);
  assert.doesNotMatch(shown(), /disabled/);
  const missing = 'This file needs "ta.key". Add it with the .ovpn file.';
  answer = () => Promise.reject(failure(missing, "invalid_file"));
  await assert.rejects(run, { message: missing });
  assert.ok(words(shown()).replace(/&quot;/g, '"').includes(`|${again}|${missing}|`));
  assert.match(shown(), /data-key="dialog-ok" disabled/);
});

test("the choices of a file are proposed for any other provider, only when both are there", () => {
  const OTHER = /<\/h1><p class="muted">Another provider\? Use its WireGuard or OpenVPN file\.<\/p>/;
  const step1 = (list) => signin.render({ providers: list }, { signin: signin.init() });
  assert.match(step1(providers), OTHER);
  assert.match(step1(readState("signed-out-soon").providers), OTHER);
  assert.doesNotMatch(step1(readState("signed-out-eight").providers), OTHER);
  assert.doesNotMatch(step1(providers.map((p) => p.id === "openvpn" ? { ...p, soon: true } : p)), OTHER);
  assert.ok(COPY.includes("| Another provider? Use its WireGuard or OpenVPN file. |"));
});

test("the texts about the files are those of COPY.md", () => {
  for (const text of [ZIP, UNEXPECTED("{file name}"), "No file chosen", "Choose the .ovpn file too.", "Choose only one .ovpn file.", "Choose 4 files at most with the .ovpn file.", "{file name} is too large. A certificate or key file has 64 KB at most.",
    "{file name} could not be read. Choose it again.", "Files chosen", "Nothing has changed. Choose the .ovpn file again, with the files that came with it."]) {
    assert.ok(COPY.includes(`| ${text} |`), text);
  }
});

// ---------- Signed in ----------

test("the header has the name of the protocol, WireGuard for a server that does not send it", () => {
  const header = (name, change) => words(page(name, "overview", change)).split("|Reconnect")[0];
  assert.match(header("signed-in-openvpn-login"), /\|ExpressVPN · OpenVPN$/);
  assert.match(header("signed-in-openvpn"), /\|OpenVPN file$/);
  assert.match(header("connected"), /\|NordVPN · WireGuard$/);
  const { status } = readState("connected");
  assert.match(header("connected", { status: { ...status, protocol: "<b>" } }), /NordVPN · &lt;b&gt;$/);
});

test("no page speaks of WireGuard with an OpenVPN file", () => {
  for (const name of ["signed-in-openvpn-login", "signed-in-openvpn", "openvpn-refused"]) {
    for (const id of ["overview", "location", "apps", "settings"]) {
      for (const change of [{}, { leak: { app: "A", inconclusive: true } }, { protection: "connecting", status: { state: "connecting", attempt: 1, protocol: "OpenVPN" } }]) {
        assert.doesNotMatch(page(name, id, change), /WireGuard|undefined/, `${name}, ${id}`);
      }
    }
  }
  const connecting = { protection: "connecting", status: { state: "connecting" } };
  assert.match(page("signed-in-openvpn", "overview", connecting), /Connecting with your OpenVPN file\./);
  assert.match(page("signed-in-openvpn", "overview", { leak: { app: "A", inconclusive: true } }), /with an OpenVPN file that uses a public DNS server/);
});

test("Location is fixed by the file", () => {
  assert.match(words(page("signed-in-openvpn-login", "location")), /\|express-nl\.ovpn\|ExpressVPN\|.*\|Your OpenVPN file sets the location\. To change it, get a file for another location from ExpressVPN, then replace this one\.\|/);
  assert.match(words(page("signed-in-openvpn", "location")), /\|Your OpenVPN file sets the location\. To change it, replace the file\.\|/);
  assert.match(page("signed-in-openvpn", "location"), /accept="\.ovpn,[^"]*" multiple data-action="replace-file"/);
});

test("Settings shows the file and the username, never as accepted by the provider", () => {
  const account = (name, change) => words(page(name, "settings", change).match(/data-region="account">(.*?)<\/section>/)[1]);
  const rest = "|Replace file|Update password|Sign out|";
  assert.equal(account("signed-in-openvpn-login"), "|Account|ExpressVPN|express-nl.ovpn|Username: mock-manual-user" + rest);
  assert.equal(account("signed-in-openvpn"), "|Account|OpenVPN file|office-nl.ovpn" + rest);
  assert.equal(account("signed-in-openvpn-login", { account: { sign: "file_login" } }), "|Account|ExpressVPN|File saved|Username and password missing" + rest);
});

test("Update password sends no file, and keeps nothing of what is typed", async () => {
  ctx.state = readState("signed-in-openvpn-login");
  settings.on.click["update-credentials"]({}, ctx);
  assert.match(ctx.shown, /id="new-username"[^>]* value="mock-manual-user"/);
  type(LOGIN.username, LOGIN.password, "new-");
  settings.on.submit["save-credentials"]({}, ctx);
  await new Promise((done) => setTimeout(done, 5));
  assert.deepEqual(sent, [["signin", { provider: "expressvpn", ...LOGIN }]]);
  assert.equal(fields["new-password"].value, "");
  assert.ok(!kept());
});

test("a refused password: the banner goes to Settings, where the form is open", () => {
  assert.match(words(page("openvpn-refused", "overview")), /\|The VPN server refused your username or password\. They may differ from those of your account\. Update your password to connect again\..*\|Update password\|/);
  ctx.state = readState("openvpn-refused");
  settings.enter(ctx);
  assert.ok(ctx.ui.settings.editing);
  assert.equal(focused.at(-1), "new-password");
});

test("Replace file sends the file alone, and says that the username and password stay", async () => {
  let run;
  ctx.state = readState("signed-in-openvpn-login");
  ctx.confirm = (content, act) => { run = act; };
  await replaceFile(ctx, [ovpn()]);
  await run();
  assert.deepEqual(sent, [["signin", { provider: "expressvpn", file: CONF, fileName: "office-nl.ovpn" }]]);
  assert.match(replaceFileDialog(ctx.state, [ovpn()]).body, /Your username and password stay the same\. If you got new ones with this file, update them in Settings\./);
  assert.doesNotMatch(replaceFileDialog(readState("signed-in-openvpn"), [ovpn()]).body, /password/);

  answer = () => Promise.reject(failure("This file needs a username and password.", "login_needed"));
  await assert.rejects(run, /^Error: This file needs a username and password\. Add them with Update password in Settings, then replace the file\.$/);
  await replaceFile(ctx, [ovpn(65537)]);
  await assert.rejects(run, /too large for an OpenVPN file/);
});

test("sign-out says what is deleted", () => {
  const say = (state) => words(dialogHTML(signOutDialog(state)));
  assert.match(say(readState("signed-in-openvpn-login")), /\|Sign out of ExpressVPN\?\|Your file, username and password are deleted from the NAS and 3 apps will use your home connection\.\|/);
  assert.match(say(readState("signed-in-openvpn")), /\|Remove your OpenVPN file\?\|You are signed out, the file is deleted from the NAS and 3 apps will use your home connection\.\|/);
});
