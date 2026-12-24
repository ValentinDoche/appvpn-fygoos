// The Location page: every state of design/location.html, with the texts of
// design/COPY.md, and what its controls send.
import assert from "node:assert/strict";
import { test } from "node:test";

import { countryNames, location } from "../../src/appvpn/ui/location.js";
import { readState } from "./states.mjs";

globalThis.document = { querySelectorAll: () => [] };

const COUNTRIES = [
  { code: "FR", name: "France", cities: [{ name: "Marseille", servers: 1 }, { name: "Paris", servers: 412 }] },
  { code: "IE", name: "Ireland", cities: [{ name: "Dublin", servers: 30 }] },
  { code: "NL", name: "Netherlands", cities: null }
];
const newUI = (change = {}) => ({ busy: false, stale: false, error: "", location: { ...location.init(), countries: COUNTRIES, ...change } });
const text = (html) => html.replace(/<[^>]*>/g, " ").replace(/\s+/g, " ");
const checked = (html) => [...html.matchAll(/data-key="([^"]*)" checked/g)].map((m) => m[1]);
const connect = (html) => html.match(/<button[^>]*data-action="connect"[^>]*>[^<]*/)[0];
const view = (state, ui) => location.render(state, ui);

function newCtx(answers, state = readState("connected")) {
  const calls = [];
  return {
    state, ui: newUI({ countries: null }), calls, renders: 0,
    render() { this.renders++; view(this.state, this.ui); },
    async request(path) { calls.push(path); const a = answers.shift(); if (a instanceof Error) throw a; return a; },
    async change(path, body) { calls.push([path, body]); return answers.shift() ?? true; },
    go(page) { calls.push("go " + page); }
  };
}
const refusal = (message, status) => Object.assign(new Error(message), { status });

test("the saved location is chosen, marked, and has nothing to connect to", () => {
  const html = view(readState("connected"), newUI());
  assert.deepEqual(checked(html), ["country-FR", "city-Paris"]);
  assert.match(text(html), /Connected to France, Paris/);
  assert.match(html, /<b>Paris<\/b><span class="chip now">Current<\/span>/);
  assert.equal(html.match(/>Current</g).length, 1);
  assert.match(connect(html), /disabled>Connect to France, Paris$/);
  assert.match(text(html), /Any country Recommended server .*FR France 2 cities .*IE Ireland Dublin .*NL Netherlands/);
  assert.match(text(html), /Marseille 1 server .*412 servers/);
});

test("servers that are not counted are not written, nor the only city of a country", () => {
  const countries = [{ code: "DZ", name: "Algeria (virtual)", servers: 0, cities: null }, { code: "GB", name: "United Kingdom", servers: 0, cities: [{ name: "London", servers: 0 }] },
    { code: "US", name: "United States", cities: [{ name: "Alabama (virtual)" }, { name: "Chicago", servers: 0 }] }];
  const h = text(view(readState("signed-in-login"), newUI({ countries, country: "GB" })));
  assert.match(h, /DZ Algeria \(virtual\) GB United Kingdom US United States 2 cities /);
  assert.match(h, /Any city London Your apps/);
  assert.doesNotMatch(h, /\d servers?|undefined/);
});

test("another choice can be connected to and keeps the Current mark", () => {
  const html = view(readState("connected"), newUI({ country: "FR", city: "Marseille" }));
  assert.deepEqual(checked(html), ["country-FR", "city-Marseille"]);
  assert.match(connect(html), /data-key="connect">Connect to France, Marseille$/);
  assert.match(html, /<b>Paris<\/b><span class="chip now">/);
});

test("a location that is saved but not reached can be tried again", () => {
  const kept = { ...readState("connected"), country: "IE", city: "Dublin" }; // the VPN stayed in Paris
  assert.doesNotMatch(connect(view(kept, newUI())), /disabled/);
  assert.doesNotMatch(connect(view(readState("blocked"), newUI())), /disabled/);
});

test("any country is a choice of its own, also when a country is saved", () => {
  const html = view(readState("connected"), newUI({ country: "" }));
  assert.deepEqual(checked(html), ["country-"]);
  assert.match(text(html), /City Choose a country to see its cities\. Your apps have no internet access/);
  assert.match(connect(html), /data-key="connect">Connect to the recommended server$/);
});

test("a country that is not offered any more counts as any country", async () => {
  const ctx = newCtx([true], { ...readState("connected"), country: "XX", city: "Nowhere" });
  ctx.ui.location.countries = COUNTRIES;
  assert.match(connect(view(ctx.state, ctx.ui)), /the recommended server$/);
  await location.on.click.connect(null, ctx);
  assert.deepEqual(ctx.calls, [["location", { country: "", city: "" }], "go overview"]);
});

test("the text about the change follows the kill switch", () => {
  const state = readState("connected");
  assert.match(view(state, newUI()), /Your apps have no internet access while the VPN changes location\./);
  assert.match(view({ ...state, killSwitch: false }, newUI()), /Your apps may use your home connection while the VPN changes location\./);
});

test("a search shows how many countries it found, and nothing else", () => {
  let html = view(readState("connected"), newUI({ search: " LAND" }));
  assert.match(text(html), /2 countries found/);
  assert.doesNotMatch(html, /Any country|>France<\/span>/);
  html = view(readState("connected"), newUI({ search: "ire" }));
  assert.match(text(html), /1 country found/);
  html = view(readState("connected"), newUI({ search: "<b>" }));
  assert.match(text(html), /No country found Check the spelling, or clear the search to see all countries\. Clear search/);
  assert.doesNotMatch(html, /aria-label="Country"|<b><b>/);
});

test("the list loads with a skeleton", () => {
  const html = view(readState("connected"), newUI({ countries: null, loading: true }));
  assert.match(html, /Loading countries…/);
  assert.match(html, /class="skel/);
  assert.doesNotMatch(html, /<button|<input/);
});

test("a failed load says so and is never repeated by itself", async () => {
  const ctx = newCtx([refusal("From the server.", 502), COUNTRIES]);
  await location.enter(ctx);
  for (let i = 0; i < 5; i++) ctx.render();
  assert.deepEqual(ctx.calls, ["countries"]);
  assert.match(text(view(ctx.state, ctx.ui)), /Can't load the countries NordVPN did not send the list\. Your current connection is not affected\. Try again/);
  assert.match(view(readState("blocked"), ctx.ui), /NordVPN did not send the list\. Check the internet connection of your NAS, or try again later\./);
  await location.on.click.reload(null, ctx);
  assert.deepEqual(ctx.calls, ["countries", "countries"]);
  assert.match(view(ctx.state, ctx.ui), /aria-label="Country"/);
});

test("an empty list is a failure of the provider in use", async () => {
  const ctx = newCtx([[], COUNTRIES], { ...readState("connected"), providerName: "Surfshark" });
  await location.enter(ctx);
  assert.match(text(view(ctx.state, ctx.ui)), /Can't load the countries Surfshark did not send the list\. Your current connection is not affected\./);
  await location.on.click.reload(null, ctx);
  assert.match(view(ctx.state, ctx.ui), /aria-label="Country"/);
});

test("NordVPN is not blamed when App VPN does not answer", async () => {
  const ctx = newCtx([refusal("App VPN is not responding. Try again.", 0)]);
  await location.enter(ctx);
  assert.doesNotMatch(view(ctx.state, ctx.ui), /NordVPN/);
  assert.match(view(ctx.state, ctx.ui), /App VPN is not responding\. Try again\./);
});

test("choosing sends nothing before Connect, and a failure stays on the page", async () => {
  const ctx = newCtx([false]);
  ctx.ui.location.countries = COUNTRIES;
  location.on.change.country({ value: "IE" }, ctx);
  location.on.change.city({ value: "Dublin" }, ctx);
  assert.deepEqual(ctx.calls, []);
  await location.on.click.connect(null, ctx);
  assert.deepEqual(ctx.calls, [["location", { country: "IE", city: "Dublin" }]]);
});

test("each list is a group of native radio inputs", () => {
  const html = view(readState("connected"), newUI());
  assert.equal(html.match(/role="radiogroup"/g).length, 2);
  assert.equal(html.match(/type="radio" class="sr" name="country"/g).length, 4);
  assert.equal(html.match(/type="radio" class="sr" name="city"/g).length, 3);
  assert.doesNotMatch(html, /role="radio"|tabindex/);
});

test("a WireGuard file shows its name and server address, without a port", () => {
  const state = readState("wireguard"), html = view(state, newUI({ countries: null }));
  assert.match(html, new RegExp(`<b>${state.account.fileName}</b><span class="muted">WireGuard file</span>`));
  assert.match(view({ ...state, providerName: "Another file" }, newUI()), /<\/b><span class="muted">Another file<\/span>/);
  assert.match(text(html), new RegExp(`Server address ${state.status.server} VPN IP address ${state.status.publicIP} `));
  assert.match(html, /Your WireGuard file sets the location\. To change it, replace the file\./);
  assert.doesNotMatch(html, /port|Connected to|Search countries/i);
});

test("the file of a brand sets the location: the help names the brand, and no country is asked for", async () => {
  for (const [provider, providerName] of [["protonvpn", "Proton VPN"], ["ipvanish", "IPV<b>anish"]]) {
    const state = { ...readState("signed-in-brand-file"), provider, providerName, country: "FR" }, ctx = newCtx([], state);
    location.enter(ctx);
    await countryNames(ctx);
    assert.deepEqual(ctx.calls, []);
    const html = view(state, ctx.ui), name = providerName.replace("<b>", "&lt;b&gt;");
    assert.ok(html.includes(`<b>proton-nl.conf</b><span class="muted">${name}</span>`));
    assert.ok(html.includes(`Your WireGuard file sets the location. To change it, create a file for another location at ${name}, then replace this one.`));
    assert.doesNotMatch(html, /Search countries|data-action="connect"/);
  }
});

test("a private key has the countries, as a token does", async () => {
  const ctx = newCtx([COUNTRIES], readState("signed-in-key"));
  await location.enter(ctx);
  assert.deepEqual(ctx.calls, ["countries"]);
  assert.match(connect(view(ctx.state, ctx.ui)), /Connect to France, Paris$/);
});

test("the server address of a file is hidden while the VPN is down", () => {
  const state = readState("wireguard"), { server } = state.status;
  const html = view({ ...state, account: { provider: "wireguard" }, status: { state: "connecting", server } }, newUI());
  assert.ok(!html.includes(server));
  assert.match(html, /<b>WireGuard file<\/b><\/div>/); // no name from before 0.4.0
});

test("Replace file asks first, then sends the file", async () => {
  const state = readState("wireguard"), sent = [];
  let dialog;
  const ctx = { state, confirm(content, run) { dialog = { content: content(state), run }; }, async send(...args) { sent.push(args); } };
  const input = { files: [{ name: "office-nl.conf", size: 20, text: async () => "[Interface]" }], value: "x" };
  await location.on.change["replace-file"](input, ctx);
  assert.equal(input.value, "");
  assert.match(dialog.content.body, /office-nl\.conf/);
  assert.deepEqual(sent, []);
  await dialog.run();
  assert.deepEqual(sent, [["signin", { provider: "wireguard", conf: "[Interface]", confName: "office-nl.conf" }]]);
  dialog = null;
  await location.on.change["replace-file"]({ files: [], value: "" }, ctx); // the file window was cancelled
  assert.equal(dialog, null);
});

test("a file has no countries to load", () => {
  const ctx = newCtx([], readState("wireguard"));
  location.enter(ctx);
  assert.deepEqual(ctx.calls, []);
});

test("nothing is said to be current once App VPN stops answering", () => {
  const html = view(readState("connected"), { ...newUI(), stale: true });
  assert.doesNotMatch(html, /Connected to|>Current</);
  assert.match(connect(html), /disabled/);
});

const OTHERS = [{ code: "FR", name: "Other France", cities: [] }], surfshark = () => ({ ...readState("connected"), provider: "surfshark", providerName: "Surfshark" });
// later is an answer that comes when it is told to.
function later() { const a = {}; a.promise = new Promise((yes, no) => Object.assign(a, { yes, no })); return a; }

test("the countries of another provider are dropped, also when the VPN names a place", async () => {
  for (const open of [location.enter, countryNames]) {
    const ctx = newCtx([COUNTRIES, OTHERS]);
    await open(ctx);
    await open(ctx);
    assert.deepEqual(ctx.calls, ["countries"], "once for the same provider");
    ctx.state = surfshark();
    const done = open(ctx);
    assert.equal(ctx.ui.location.countries, null);
    await done;
    assert.deepEqual(ctx.ui.location.countries, OTHERS);
  }
  const ctx = newCtx([COUNTRIES, []]);
  await countryNames(ctx);
  ctx.state = surfshark();
  await countryNames(ctx);
  assert.equal(ctx.ui.location.countries, null);
});

test("an answer about another provider that comes late is ignored", async () => {
  for (const open of [location.enter, countryNames]) {
    for (const end of ["yes", "no"]) {
      const [slow, quick] = [later(), later()], ctx = newCtx([slow.promise, quick.promise]);
      const first = open(ctx);
      ctx.state = surfshark();
      const second = open(ctx);
      slow[end](end === "yes" ? COUNTRIES : refusal("Too late.", 502));
      await first;
      assert.equal(ctx.ui.location.countries, null);
      assert.equal(ctx.ui.location.error, "");
      quick.yes(OTHERS);
      await second;
      assert.deepEqual(ctx.ui.location.countries, OTHERS);
    }
  }
});

test("the names of the file and of the provider are escaped", () => {
  const evil = "<img src=x>", state = readState("wireguard");
  for (const account of [{ fileName: evil }, {}]) {
    const html = view({ ...state, providerName: evil, account, status: { ...state.status, server: evil, publicIP: evil } }, newUI());
    assert.doesNotMatch(html, /<img/);
    assert.equal(html.match(/&lt;img src=x&gt;/g).length, account.fileName ? 5 : 4); // header, card, server, address
  }
});
