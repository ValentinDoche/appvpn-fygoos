// The pages are pure: every one is rendered with every sample state.
import assert from "node:assert/strict";
import { test } from "node:test";

import { createStore } from "../../src/appvpn/ui/core.js";
import { dialogHTML, signOutDialog } from "../../src/appvpn/ui/dialog.js";
import { PAGES, frameHTML, mainHTML, pageID, visit } from "../../src/appvpn/ui/frame.js";
import { age, ago, appChip, bytes, count, duration, esc, notice, until } from "../../src/appvpn/ui/parts.js";
import { banner, status } from "../../src/appvpn/ui/banner.js";
import { readState, stateNames } from "./states.mjs";

const COUNTRIES = [{ code: "FR", name: "France", servers: 40, cities: [{ name: "Paris", servers: 20 }, { name: "Marseille", servers: 1 }] }];

function newUI(change = {}) {
  const { ui } = createStore({ fetch() {}, changed() {} });
  for (const id of Object.keys(PAGES)) ui[id] = PAGES[id].init();
  ui.location.countries = COUNTRIES;
  return Object.assign(ui, change);
}

// checkHTML finds what a page must never hold.
function checkHTML(html, where) {
  assert.doesNotMatch(html, /undefined|\[object|NaN|null/, where);
  assert.doesNotMatch(html, /[\u2013\u2014]/, where + ": a dash as punctuation");
  assert.doesNotMatch(html, / style=| on\w+=|aria-live|role="alert"/, where);
  const open = [];
  for (const [, close, tag] of html.matchAll(/<(\/?)([a-z][a-z0-9]*)(?:"[^"]*"|[^">])*>/g)) {
    if (close) assert.equal(open.pop(), tag, where + ": closing " + tag);
    else if (tag !== "input") open.push(tag);
  }
  assert.deepEqual(open, [], where + ": left open");
  for (const name of ["data-region", "data-key", "data-scroll", "id"]) {
    const values = [...html.matchAll(new RegExp(` ${name}="([^"]*)"`, "g"))].map((m) => m[1]);
    assert.equal(new Set(values).size, values.length, `${where}: ${name} twice in ${values}`);
  }
  for (const [control] of html.matchAll(/<(?:button|input|a) [^>]*>/g)) assert.match(control, / data-key="[^"]+"/, where + ": " + control);
}

for (const name of stateNames) {
  test(`every page renders the state ${name}`, () => {
    const state = readState(name), ids = state.signedIn ? ["overview", "location", "apps", "settings"] : ["signin"];
    for (const id of ids) {
      assert.equal(pageID(state, "#" + id), id);
      for (const [mood, change] of Object.entries({ idle: {}, stale: { stale: true, updatedAt: 1 }, busy: { busy: true }, testing: { testing: true }, error: { error: "It <failed>." } })) {
        const ui = newUI(change);
        checkHTML(frameHTML(state, ui, id) + mainHTML(state, ui, id), `${name}, ${id}, ${mood}`);
      }
    }
  });
}

test("every page takes the name of the provider from the state", () => {
  for (const name of ["connected", "connecting", "no-app", "rules-failed"]) {
    const state = { ...readState(name), provider: "surfshark", providerName: "Surf<i>shark" };
    for (const change of [{}, { countries: null, error: "No.", noAnswer: true }, { editing: true }]) {
      const ui = newUI();
      Object.assign(ui.location, change);
      Object.assign(ui.settings, change);
      const all = Object.fromEntries(["overview", "location", "apps", "settings"].map((id) => [id, mainHTML(state, ui, id)]));
      all.dialog = dialogHTML(signOutDialog(state));
      for (const [id, html] of Object.entries(all)) {
        assert.doesNotMatch(html, /NordVPN|Nord Account|<i>shark/, `${name}, ${id}`);
        if (id === "overview" || id === "dialog" || (id === "location" && change.noAnswer) || (id === "settings" && !change.editing)) {
          assert.match(html, /Surf&lt;i&gt;shark/, `${name}, ${id}`);
        }
      }
    }
  }
  const file = { ...readState("wireguard"), providerName: "Another file", account: { provider: "wireguard" } };
  for (const id of ["overview", "location", "settings"]) {
    const html = mainHTML(file, newUI(), id);
    assert.match(html.split("</header>")[1], />Another file</, id); // the header is not enough
    assert.doesNotMatch(html, />WireGuard file</, id);
  }
});

test("no page speaks of a token to a user who signed in with a password", () => {
  const state = readState("signed-in-login"), ui = newUI();
  for (const id of ["overview", "location", "apps", "settings"]) assert.doesNotMatch(frameHTML(state, ui, id) + mainHTML(state, ui, id), /token/i, id);
  assert.doesNotMatch(dialogHTML(signOutDialog(state)), /token/i);
});

test("no page speaks of a token nor of a password to a user who signed in with a private key or a file", () => {
  for (const name of ["signed-in-key", "key-no-answer", "signed-in-brand-file"]) {
    const state = readState(name), ui = newUI();
    const all = [{}, { editing: true }, { editing: true, saving: true }].flatMap((change) => {
      Object.assign(ui.settings, change);
      return ["overview", "location", "apps", "settings"].map((id) => frameHTML(state, ui, id) + mainHTML(state, ui, id));
    });
    assert.doesNotMatch(all.join("").replace(/(type|autocomplete)="(new-)?password"/g, "") + dialogHTML(signOutDialog(state)), /token|password/i, name);
  }
});

test("before the first state the window shows a skeleton", () => {
  const ui = newUI();
  checkHTML(frameHTML(null, ui, null) + mainHTML(null, ui, null), "loading");
  assert.match(mainHTML(null, ui, null), /class="skel/);
  assert.match(mainHTML(null, ui, null), /<h1>Overview<\/h1>.*<b>Loading<\/b>/s);
  assert.match(frameHTML(null, ui, null), /aria-label="Loading"/);
  assert.deepEqual([...frameHTML(null, ui, null).matchAll(/<a href="#(\w+)"/g)].map((m) => m[1]), ["overview", "location", "apps", "settings"]);
});

// fresh-install.json is what the daemon answered with an empty folder and no app.
test("right after an install the window offers every provider", () => {
  const state = readState("fresh-install"), id = pageID(state, ""), html = mainHTML(state, newUI(), id);
  assert.deepEqual([id, state.apps, state.portForward], ["signin", [], undefined]);
  assert.deepEqual([...html.matchAll(/data-action="provider" data-id="(\w+)"/g)].map((m) => m[1]), state.providers.map((p) => p.id));
  assert.equal(state.providers.length, 9);
});

test("a user who is not an admin sees one sentence and nothing to click", () => {
  const ui = newUI({ forbidden: true }), html = frameHTML(null, ui, null) + mainHTML(null, ui, null);
  checkHTML(html, "forbidden");
  assert.match(html, /<h1[^>]*>Open App VPN from the FygoOS desktop, as an admin\.<\/h1>/);
  assert.doesNotMatch(html, /<button|<a /);
});

test("without any answer the window offers to try again", () => {
  const ui = newUI({ loadFailed: true }), html = mainHTML(null, ui, null);
  checkHTML(html, "load failed");
  assert.match(html, /<h1[^>]*>App VPN is not responding<\/h1><p[^>]*>Check that it is running in the App Center, then try again\.<\/p>/);
  assert.match(html, /data-action="retry"/);
});

test("the dot follows the protection word of the server", () => {
  const words = { protected: "ok", blocked: "warn", connecting: "warn", exposed: "bad", none: "", unknown: "", constructor: "" };
  for (const [protection, tone] of Object.entries(words)) assert.equal(status({ protection }, {}).tone, tone, protection);
  assert.equal(status({}, {}).title, "Status unknown");
  assert.match(frameHTML(readState("exposed"), newUI(), "overview"), /class="dot bad"[^>]*aria-label="Apps exposed"/);
});

test("nothing says protected once App VPN stops answering", () => {
  const state = readState("connected"), ui = newUI({ stale: true, updatedAt: 1 });
  assert.match(frameHTML(state, ui, "overview"), /aria-label="Status unknown"/);
  for (const id of ["overview", "location", "apps", "settings"]) {
    const html = mainHTML(state, ui, id);
    assert.doesNotMatch(html, /chip ok|>Protected</, id);
    assert.match(html, /App VPN is not responding\./, id);
    assert.match(html, /The information below is from <span class="num" data-age="1" data-quiet><\/span>\./, id);
    assert.match(html, /data-action="retry"[^>]*>Try again</, id);
  }
});

test("an app chip has the word of COPY.md, first match wins", () => {
  const app = { running: true, selected: true, protection: "protected" };
  const word = (change, ui = {}) => appChip({ ...app, ...change }, ui).replace(/<[^>]*>/g, "");
  assert.equal(word({}), "Protected");
  assert.equal(word({ protection: "blocked" }), "Blocked");
  assert.equal(word({ protection: "exposed" }), "Exposed");
  assert.equal(word({ protection: "unknown" }), "Unknown");
  assert.equal(word({ protection: undefined }), "Unknown");
  assert.equal(word({}, { stale: true }), "Unknown");
  assert.equal(word({ running: false, protection: "stopped" }), "Stopped");
  assert.equal(word({ selected: false, protection: "off" }), "Not using VPN");
  assert.equal(word({ missing: true, running: false }), "Not found");
  assert.equal(word({ selected: false, recovered: true }), "Choose again");
  assert.equal(word({ docker: true, protection: "unsupported" }), "Docker app, not supported yet");
});

test("a blocked leak test is not shown as a leak", () => {
  const html = mainHTML(readState("leak-blocked"), newUI(), "overview");
  assert.doesNotMatch(html, /leak found/i);
  assert.match(html, /Blocked<\/p>/);
});

test("names from the NAS are escaped", () => {
  const state = readState("connected");
  state.apps[0].title = state.apps[0].name = '"><img src=x onerror=alert(1)>';
  state.status.server = state.status.city = "<b>x</b>";
  for (const id of ["overview", "apps", "location"]) assert.doesNotMatch(mainHTML(state, newUI(), id), /<img|<b>x/, id);
  assert.equal(esc(`<&"'>`), "&lt;&amp;&quot;&#39;&gt;");
  assert.doesNotMatch(banner({ status: status(null), text: "<i>" }) + notice("<i>") + dialogHTML({ title: "<i>", ok: "<i>", body: "" }, { error: "<i>" }), /<i>/);
});

test("the dialog starts on Cancel and both buttons wait for the action", () => {
  const content = { title: "Sign out?", body: "<p>Text.</p>", ok: "Sign out", danger: true };
  assert.match(dialogHTML(content), /data-key="dialog-cancel" autofocus>Cancel/);
  assert.match(dialogHTML(content), /class="btn danger" data-key="dialog-ok">Sign out/);
  assert.equal(dialogHTML(content, { running: true }).match(/ disabled/g).length, 2);
  assert.match(dialogHTML(content, { error: "No." }), /role="alert"[^>]*>.*<p>No\.<\/p>/);
});

test("values are written as in COPY.md", () => {
  assert.deepEqual([0, 12, 130, 240, 720, 11520, 7200].map(duration), ["0 s", "12 s", "2 min 10 s", "4 min", "12 min", "3 h 12 min", "2 h"]);
  assert.deepEqual([0, 999, 11800000, 84e9].map(bytes), ["0 B", "999 B", "11.8 MB", "84 GB"]);
  assert.deepEqual([count(1, "app"), count(2, "app"), count(2, "city", "cities")], ["1 app", "2 apps", "2 cities"]);
  assert.deepEqual([ago(6), ago(12), age(6)], ["just now", "12 s ago", "6 s ago"]);
  assert.deepEqual([until(0), until(29.2)], ["Trying again…", "Next try in 30 s."]);
});

test("without the name of the provider, its id is shown, never undefined nor nothing", () => {
  for (const [name, id] of [["connected", "nordvpn"], ["wireguard", "wireguard"]]) {
    for (const providerName of [undefined, null, ""]) {
      const state = { ...readState(name), providerName, account: undefined }, ui = newUI();
      for (const page of ["overview", "location", "apps", "settings"]) checkHTML(mainHTML(state, ui, page), name + ", " + page);
      assert.match(mainHTML(state, ui, "overview"), new RegExp(`<span class="muted provider">${id}[< ]`));
      assert.match(mainHTML(state, ui, "settings"), new RegExp(`<b[^>]*>${id}</b>`));
      Object.assign(ui.location, { countries: null, noAnswer: true });
      assert.match(mainHTML(state, ui, "location"), new RegExp(id === "wireguard" ? "<b>wireguard</b>" : ">nordvpn did not send the list"));
      assert.match(dialogHTML(signOutDialog(state)), id === "wireguard" ? /Remove your WireGuard file\?/ : /Sign out of nordvpn\?/);
    }
  }
});

test("a page opens again when the provider changes, not at each refresh", () => {
  const state = readState("connected"), now = visit(state, "location");
  assert.equal(visit({ ...state, country: "DE" }, "location"), now);
  assert.notEqual(visit({ ...state, provider: "surfshark" }, "location"), now);
  assert.notEqual(visit(state, "apps"), now);
  assert.equal(visit(null, null), null);
});
