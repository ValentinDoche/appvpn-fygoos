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

test("a logo has the size asked for and the colours of its brand", () => {
  assert.match(mark("nordvpn", 32), /width="32" height="32" viewBox="0 0 24 24" aria-hidden="true"><path fill="#4687FF" d="M/);
  assert.deepEqual([...mark("cyberghost").matchAll(/<path fill="(#\w+)" d="M/g)].map((m) => m[1]), ["#FFCC00", "#313131"]);
  for (const id of ids.filter((i) => mark(i).startsWith("<svg"))) {
    assert.match(mark(id), /^<svg [^>]*>(<path fill="#[0-9A-F]{6}" d="[\w .-]+"><\/path>)+<\/svg>$/, id);
  }
});

test("only IPVanish still has letters", () => {
  assert.deepEqual(ids.filter((id) => mark(id).startsWith("<span")), ["ipvanish"]);
});

test("in the dark theme every logo has the same light plate", () => {
  const css = readFileSync(new URL("../../src/appvpn/ui/app.css", import.meta.url), "utf8");
  assert.match(css, /^:root\.dark \.mark \{ padding: 4px; background: var\(--plate\); \}$/m);
  assert.match(css.slice(css.indexOf(":root.dark {")), /--plate: #FFFFFF;/);
  // "Soon": dimmed, the letters too, and after the rule of the light theme.
  assert.match(css, /^\.choice\.soon \.mark \{ filter: grayscale\(1\); \}\n.*\n:root\.dark \.choice\.soon :is\(\.mark, \.mono\) \{ filter: grayscale\(1\) brightness\(0\.\d\); \}$/m);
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
