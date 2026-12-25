// Port forwarding: the card of Settings, the row of Overview, the notes of
// Location, and what the controls send. Sentences: design/COPY.md, 3.4, 3.6, 3.8.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { PAGES, mainHTML } from "../../src/appvpn/ui/frame.js";
import { createStore } from "../../src/appvpn/ui/core.js";
import { readState, stateNames } from "./states.mjs";

const COPY = readFileSync(new URL("../../design/COPY.md", import.meta.url), "utf8").replace(/\r?\n/g, " ");
const PIA = "Private Internet Access", AT = "127.0.0.1:8080";
const FAILED = PIA + " refused to give a port. App VPN keeps trying.";
const UNUSED = "No app uses this port yet. Enter it in your app.", NOT_HERE = "Port forwarding is not available at this location.";
const LOGIN = "qBittorrent asks for a password, which App VPN can't give. Enter the port by hand: Tools › Options › Connection › Port used for incoming connections.";
const TAKEN = "Another program uses this port, so it is kept closed. Turn this off and on for another port.";

// The sentences of each state: those read by a screen reader, in their order.
const SAYS = {
  "pf-off": [],
  "pf-waiting": ["Waiting for the VPN."],
  "pf-asking": ["Asking for a port…"],
  "pf-active": ["Port 47047", UNUSED],
  "pf-used": ["Port 47047", "qBittorrent uses this port."],
  "pf-taken": ["Port 47047", TAKEN],
  "pf-unavailable": ["Not available at this location."],
  "pf-unavailable-any": ["This server can't give a port."],
  "pf-failed": [FAILED],
  "pf-qbt-setting": ["Port 47047", "Setting the port in qBittorrent…"],
  "pf-qbt-set": ["Port 47047", "qBittorrent uses this port."],
  "pf-qbt-set-only": ["Port 47047", "The port is set in qBittorrent."],
  "pf-qbt-no-answer": ["Port 47047", "qBittorrent does not answer. Check the address, and that it is running."],
  "pf-qbt-login": ["Port 47047", LOGIN],
  "pf-qbt-other": ["Port 47047", "This address is not the one of qBittorrent."],
  "pf-qbt-not-chosen": ["Port 47047", TAKEN, "The program at this address is not a chosen app."]
};

const plain = (html) => html.replace(/<svg.*?<\/svg>/g, "").replace(/<[^>]*>/g, "").replace(/&#39;/g, "'").replace(/&amp;/g, "&");
const live = (html) => [...html.matchAll(/<(p|span)[^>]* data-live="[^"]*"[^>]*>(.*?)<\/\1>/g)].map((m) => plain(m[2]));
const region = (html, name) => html.match(new RegExp(`data-region="${name}">(.*?)</section>`))?.[1] ?? "";
const button = (html, key) => html.match(new RegExp(`<button[^>]*data-key="${key}"[^>]*>`))?.[0];
const input = (html) => html.match(/<input[^>]*data-key="qbt-address"[^>]*>/)?.[0];
const settled = () => new Promise((done) => setImmediate(done));

// setup is one page in a state, with a window that records what it asks.
function setup(name, page = "settings", { fail, change = {}, answer } = {}) {
  const { ui } = createStore({ fetch() {}, changed() {} }), calls = [], state = { ...readState(name), ...change };
  for (const id of Object.keys(PAGES)) ui[id] = PAGES[id].init();
  const ctx = {
    state, ui, calls, card: "", html: "",
    render() { ctx.html = mainHTML(ctx.state, ui, page); ctx.card = region(ctx.html, "port"); },
    async refresh() { calls.push(["refresh"]); },
    async send(path, body) { calls.push([path, body]); if (fail) throw fail; if (answer) ctx.state = answer; ctx.render(); },
    async change(path, body) { calls.push([path, body]); return !fail; }
  };
  const fields = {};
  globalThis.document = {
    activeElement: null, body: { append() {} }, hasFocus: () => true, execCommand: () => false,
    querySelector: (q) => fields[q.match(/data-key="([^"]+)"/)[1]] ??= { value: "", focus() { this.focused = true; } },
    createElement: () => ({ select() {}, remove() {} })
  };
  ctx.field = (key) => document.querySelector(`[data-key="${key}"]`);
  ctx.click = (action) => PAGES[page].on.click[action]({}, ctx);
  ctx.type = (value) => { ctx.field("qbt-address").value = value; PAGES[page].on.input["qbt-address"](ctx.field("qbt-address"), ctx); };
  ctx.save = (value) => { ctx.type(value); PAGES[page].on.submit["save-qbt"]({}, ctx); return settled(); };
  ctx.render();
  return ctx;
}

function setClipboard(clipboard) {
  Object.defineProperty(globalThis, "navigator", { value: { clipboard }, configurable: true });
}

test("every state of the port and of qBittorrent has its sentences, read by screen readers", () => {
  assert.deepEqual(stateNames.filter((n) => n.startsWith("pf-")), Object.keys(SAYS).sort());
  for (const [name, says] of Object.entries(SAYS)) assert.deepEqual(live(setup(name).card), says, name);
});

test("the texts of the card are those of COPY.md", () => {
  const asWritten = (text) => text.replace("47047", "{port}").replace(/^qBittorrent uses/, "{app} uses");
  for (const [name, says] of Object.entries(SAYS)) {
    const fixed = [...setup(name).card.replace(/<svg.*?<\/svg>/g, "").matchAll(/>([^<]+)</g)].map((m) => m[1].replace(/&#39;/g, "'"));
    for (const text of [...says, ...fixed].map(asWritten)) {
      if (text !== FAILED) assert.ok(COPY.includes(`| ${text} |`) || COPY.includes(`"${text}"`), `${name}: "${text}" is not in COPY.md`);
    }
  }
});

test("when all is well the card has nothing more than its switches, the port, the address and one sentence", () => {
  assert.equal(plain(setup("pf-qbt-set").card).replace(/\s+/g, " "), "Port forwardingLets other people reach a chosen app.Port 47047CopyqBittorrent uses this port." +
    "Set it in qBittorrentAlso turns off UPnP in qBittorrent.qBittorrent address");
  assert.equal(plain(setup("pf-off").card), "Port forwardingLets other people reach a chosen app.");
});

test("a provider that can't forward ports has no word about it, on any page", () => {
  for (const name of stateNames.filter((n) => !readState(n).portForward && readState(n).signedIn)) {
    for (const page of ["overview", "location", "settings"]) {
      const { ui, state } = setup(name, page);
      ui.location.countries = [{ code: "US", name: "United States", noPort: true, cities: [] }];
      assert.doesNotMatch(mainHTML(state, ui, page), /port forwarding|data-region="port"|<dt>Port</i, `${name}, ${page}`);
    }
  }
});

test("the first switch sends one explicit value, and shows the rest only when on", () => {
  const off = setup("pf-off");
  assert.match(button(off.card, "portForward"), /role="switch" aria-checked="false" aria-labelledby="port-title" aria-describedby="portForward-text"/);
  assert.match(off.card, /<h2 class="lbl" id="port-title">Port forwarding<\/h2>/);
  assert.equal(button(off.card, "qbittorrent"), undefined);
  off.click("portForward");
  assert.deepEqual(off.calls, [["options", { portForward: true }]]);
  const on = setup("pf-active");
  assert.match(button(on.card, "portForward"), /aria-checked="true"/);
  assert.match(button(on.card, "qbittorrent"), /aria-checked="false" aria-labelledby="qbittorrent-label" aria-describedby="qbittorrent-text"/);
  assert.equal(input(on.card), undefined);
  on.click("portForward");
  assert.deepEqual(on.calls, [["options", { portForward: false }]]);
});

test("the qBittorrent switch keeps the address, and has no username nor password", () => {
  const off = setup("pf-active"), on = setup("pf-qbt-login");
  off.click("qbittorrent");
  on.click("qbittorrent");
  assert.deepEqual([off.calls, on.calls], [[["qbittorrent", { on: true }]], [["qbittorrent", { on: false }]]]);
  assert.match(input(on.card), new RegExp(`value="${AT}">`));
  assert.match(on.card, /<label for="qbt-address">qBittorrent address<\/label>/);
  assert.equal(on.card.match(/<input/g).length, 1);
  assert.doesNotMatch(on.card, /type="password"|username/i);
});

test("a new address is sent as typed without its spaces, then shown as the server saved it", async () => {
  const answer = readState("pf-qbt-setting");
  answer.portForward.qbittorrent.address = "127.0.0.1:48080";
  const ctx = setup("pf-qbt-no-answer", "settings", { answer });
  await ctx.save(" http://127.0.0.1:48080/ ");
  assert.deepEqual(ctx.calls, [["qbittorrent", { on: true, address: "http://127.0.0.1:48080/" }]]);
  assert.equal(ctx.field("qbt-address").value, "127.0.0.1:48080");
  assert.ok(ctx.field("qbt-address").focused);
  assert.doesNotMatch(ctx.card, /aria-invalid|data-key="save-qbt"/);
});

test("Save is there only while the field has another address", async () => {
  const ctx = setup("pf-qbt-set"), shown = () => !!button(ctx.card, "save-qbt");
  assert.ok(!shown());
  await ctx.save(AT); // Enter
  assert.deepEqual(ctx.calls, []);
  for (const [typed, expected] of [["127.0.0.1:80801", true], [AT, false], ["", true]]) {
    ctx.type(typed);
    assert.equal(shown(), expected, typed);
  }
});

test("a switch forgets the address typed once it is turned, and keeps it with Save when that failed", async () => {
  for (const action of ["qbittorrent", "portForward"]) {
    for (const fail of [undefined, new Error("No.")]) {
      const ctx = setup("pf-qbt-set", "settings", { fail });
      ctx.type("127.0.0.1:48080");
      await ctx.click(action);
      ctx.render();
      assert.equal(!!button(ctx.card, "save-qbt"), !!fail, action);
      if (!fail) continue;
      ctx.calls.length = 0;
      await ctx.save("127.0.0.1:48080"); // Enter still sends it
      assert.deepEqual(ctx.calls[0], ["qbittorrent", { on: true, address: "127.0.0.1:48080" }], action);
    }
  }
});

test("what is typed while an address is saved stays, with Save", async () => {
  for (const fail of [undefined, new Error("Refused.")]) {
    const ctx = setup("pf-qbt-set", "settings", { fail }), saving = ctx.save("127.0.0.1:1"), later = "127.0.0.1:2";
    ctx.type(later);
    await saving;
    assert.equal(ctx.field("qbt-address").value, later);
    assert.match(button(ctx.card, "save-qbt"), /type="submit"/);
    assert.doesNotMatch(ctx.card, /Refused|aria-invalid/, "it was about the other address");
  }
});

test("an empty or refused address is said under the field, which gets the focus", async () => {
  const refused = "This address is not the one of your NAS. Use 127.0.0.1 with the port of qBittorrent.";
  const ctx = setup("pf-qbt-set", "settings", { fail: Object.assign(new Error(refused), { code: "invalid_address", status: 400 }) });
  for (const [typed, error, calls] of [["  ", "Enter the address of qBittorrent.", 0], ["192.0.2.7:8080", refused, 2]]) {
    ctx.field("qbt-address").focused = false;
    await ctx.save(typed);
    assert.equal(ctx.calls.length, calls); // the POST, then a read of the state
    assert.match(input(ctx.card), /aria-describedby="qbt-address-error" aria-invalid="true"/);
    assert.ok(ctx.card.includes(`id="qbt-address-error" data-live="assertive"`) && plain(ctx.card).includes(error));
    assert.ok(ctx.field("qbt-address").focused);
    assert.equal(ctx.field("qbt-address").value, typed, "what is typed stays");
    assert.doesNotMatch(ctx.html, /192\.0\.2\.7/);
    ctx.type("127.0.0.1:1");
    assert.doesNotMatch(ctx.card, /aria-invalid/);
  }
});

test("without a port, the window offers what can give one", () => {
  const chosen = setup("pf-unavailable"), any = setup("pf-unavailable-any");
  assert.match(chosen.card, /<a class="link" href="#location"[^>]*>Change location<\/a>/);
  assert.equal(button(chosen.card, "port-reconnect"), undefined);
  assert.match(button(any.card, "port-reconnect"), /data-action="reconnect"/);
  any.click("reconnect");
  assert.deepEqual(any.calls, [["reconnect", undefined]]);
  for (const name of ["pf-taken", "pf-qbt-not-chosen"]) assert.equal(setup(name).card.match(/href="#apps"/g).length, 1, name);
});

test("nothing can be changed while a change runs or when App VPN does not answer", () => {
  for (const mood of [{ busy: true }, { stale: true }]) {
    const { ui, state } = setup("pf-qbt-set");
    Object.assign(ui, mood);
    ui.settings.addressChanged = true;
    const card = region(mainHTML(state, ui, "settings"), "port");
    for (const key of ["portForward", "qbittorrent", "save-qbt"]) assert.match(button(card, key), / disabled/, key);
    assert.doesNotMatch(button(card, "copy-port"), / disabled/);
  }
});

test("Overview has the port only while there is one, and Copy only when it can be used", () => {
  const row = (name) => plain(setup(name, "overview").html.match(/<dt>Port<\/dt><dd[^>]*>(.*?)<\/dd>/)?.[1] ?? "none");
  for (const name of Object.keys(SAYS)) {
    assert.equal(row(name), readState(name).portForward.state !== "active" ? "none" : ["pf-taken", "pf-qbt-not-chosen"].includes(name) ? "47047, kept closed" : "47047Copy", name);
  }
});

test("a port that fails changes neither the banner nor the dot", () => {
  const banner = (name) => region(setup(name, "overview").html, "banner");
  for (const name of ["pf-failed", "pf-taken", "pf-unavailable"]) assert.equal(banner(name), banner("pf-off"), name);
});

for (const page of ["overview", "settings"]) {
  test(`the port is copied from ${page}, with or without the clipboard of the browser`, async (t) => {
    t.mock.timers.enable({ apis: ["setTimeout"] });
    let clipboard = "";
    setClipboard({ writeText: async (text) => { clipboard = text; } });
    const ctx = setup("pf-active", page);
    assert.match(button(ctx.html, "copy-port"), /aria-label="Copy port"/);
    ctx.click("copy-port");
    await settled();
    assert.equal(clipboard, "47047");
    assert.match(ctx.html, /data-key="copy-port">Copied<\/button><span class="sr" data-live="polite">Port copied</);
    t.mock.timers.tick(3000);
    assert.match(ctx.html, /aria-label="Copy port">Copy</);

    setClipboard(undefined);
    ctx.click("copy-port");
    await settled();
    assert.match(plain(ctx.html), /Can't copyCan't copy here\. Enter the port by hand\./);
    document.execCommand = () => true;
    ctx.click("copy-port");
    await settled();
    assert.match(ctx.html, />Port copied</);
    assert.deepEqual(ctx.calls, []);
  });
}

test("Location: a country without ports says so, only with the setting on, and can still be chosen", () => {
  const COUNTRIES = [{ code: "FR", name: "France", cities: [{ name: "Paris" }, { name: "Lyon", noPort: true }] },
    { code: "US", name: "United States", noPort: true, cities: [{ name: "Chicago", noPort: true }, { name: "Denver", noPort: true }] }];
  const view = (name, choice) => {
    const { ui, state } = setup(name, "location");
    Object.assign(ui.location, { countries: COUNTRIES, ...choice });
    return mainHTML(state, ui, "location");
  };
  const count = (html, text) => html.split(text).length - 1, US = { country: "US", city: "" };
  const html = view("pf-active", US);
  assert.match(html, /United States<\/span><span class="muted small">No port forwarding<\/span>/);
  assert.equal(count(html, "No port forwarding"), 1, "not on each of its cities");
  assert.match(region(html, "city"), new RegExp(`<p class="small" data-live="polite">${NOT_HERE}</p><p class="muted small">Your apps`));
  assert.match(button(html, "connect"), /data-key="connect">$/);
  assert.equal(count(view("pf-active", { country: "FR", city: "Paris" }), NOT_HERE), 0);
  const lyon = view("pf-active", { country: "FR", city: "Lyon" });
  assert.deepEqual([count(lyon, "No port forwarding"), count(lyon, NOT_HERE)], [2, 1], "one city, and the United States");
  assert.doesNotMatch(view("pf-off", US), /port forwarding/i);
});

test("what the server sends about the port is escaped", () => {
  const evil = "<img src=x>";
  for (const change of [{ state: "failed", error: evil }, { state: "active", port: evil, app: evil }, { state: "active", port: evil, taken: true }]) {
    for (const now of ["no_answer", "not_chosen"]) {
      const portForward = { on: true, ...change, qbittorrent: { on: true, address: `"${evil}`, state: now } };
      for (const page of ["overview", "settings"]) assert.doesNotMatch(setup("pf-active", page, { change: { portForward } }).html, /<img/);
    }
  }
});

test("a state of the port that this window does not know draws the card without a sentence", () => {
  const portForward = { on: true, state: "later", qbittorrent: { on: true, address: AT, state: "later" } };
  assert.deepEqual(live(setup("pf-active", "settings", { change: { portForward } }).card), []);
});

test("in one column the cards of Overview keep the height of their content", () => {
  const css = readFileSync(new URL("../../src/appvpn/ui/app.css", import.meta.url), "utf8");
  assert.match(css.match(/@media \(max-width: 1099\.98px\) \{(.*?)\n\}/s)[1], /^ {2}\.content\.fit > \.grid2, \.content\.fit > \.cols \{ flex: none; min-height: 0; \}$/m);
});
