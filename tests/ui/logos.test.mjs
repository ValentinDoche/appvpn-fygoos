// The logos: one for each provider that the server knows.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { mark } from "../../src/appvpn/ui/logos.js";
import { logo } from "../../src/appvpn/ui/parts.js";

const GO = readFileSync(new URL("../../src/appvpn/provider.go", import.meta.url), "utf8");
const registry = GO.match(/^var registry = .*?^\}/ms)[0];
const ids = [...registry.matchAll(/\{id: (?:"(\w+)"|(\w+)),/g)].map(([, id, constant]) => id ?? GO.match(new RegExp(`${constant}\\s*= "(\\w+)"`))[1]);

test("every provider of the registry has a mark, the hidden ones too", () => {
  assert.equal(ids.length, registry.match(/name: "/g).length);
  assert.ok(ids.includes("nordvpn") && ids.includes("cyberghost"));
  for (const id of ids) {
    assert.match(mark(id), /^<(svg|span) class="(mark|mono)"[^>]* aria-hidden="true">.+<\/\1>$/, id);
    assert.equal(logo(id, "Name", 40), mark(id, 40), id);
  }
});

test("a logo has the size asked for and the colour of the text", () => {
  assert.match(mark("nordvpn", 32), /width="32" height="32" viewBox="0 0 24 24" fill="currentColor"/);
});

test("an id without a mark falls back to the letters of the name, never an error", () => {
  const letters = (id, name) => logo(id, name, 40).match(/^<span class="mono" aria-hidden="true">(.*)<\/span>$/)[1];
  assert.equal(letters("mullvad", "Mullvad"), "M");
  assert.equal(letters("toString", "some VPN service"), "SV");
  assert.equal(letters("x", "<b> &"), "&lt;&amp;");
  for (const name of ["", undefined, null]) assert.equal(letters("x", name), "");
});

test("the letters have the size of the logo they replace", () => {
  const css = readFileSync(new URL("../../src/appvpn/ui/app.css", import.meta.url), "utf8");
  assert.match(css, /^\.mono \{ width: 32px; height: 32px; .*border-radius: var\(--r-s\);.* font-size: var\(--f-xs\);/m);
  assert.match(css, /^\.choice \.mono \{ width: 40px; height: 40px; border-radius: var\(--r-m\); font-size: var\(--f-m\); \}$/m);
});
