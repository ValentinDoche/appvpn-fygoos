// The sizes of the window (design/RESPONSIVE.md), as far as they can be checked
// without a browser: the queries of app.css, and what is known only by hovering.
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { test } from "node:test";

import { PAGES, frameHTML, mainHTML } from "../../src/appvpn/ui/frame.js";
import { createStore } from "../../src/appvpn/ui/core.js";
import { readState, stateNames } from "./states.mjs";

const UI = new URL("../../src/appvpn/ui/", import.meta.url);
const css = readFileSync(new URL("app.css", UI), "utf8");
const blocks = [...css.matchAll(/@media ([^{]+) \{(?:\n(.*?)\n\}| ([^\n]*) \})$/gms)].map(([, query, long, short]) => ({ query, rules: long ?? short }));
const sizes = blocks.filter((b) => !b.query.includes("prefers-reduced-motion"));

// matches is matchMedia for the only queries that app.css may have.
function matches(query, width, height) {
  return query.split(", ").some((part) => part.split(" and ").every((condition) => {
    const [, side, what, px] = condition.match(/^\((min|max)-(width|height): ([\d.]+)px\)$/) || assert.fail("unknown condition " + condition);
    const now = what === "width" ? width : height;
    return side === "min" ? now >= px : now <= px;
  }));
}
const at = (width, height) => sizes.filter((b) => matches(b.query, width, height));
const rules = (width, height) => at(width, height).map((b) => b.rules).join("\n");

test("no query matches the default window, so its picture never changes", () => {
  assert.equal(blocks.length, css.match(/@media/g).length, "every query was read");
  assert.deepEqual(at(1100, 596).map((b) => b.query), []);
  assert.notEqual(at(1099, 596).length, 0);
  assert.notEqual(at(1100, 700).length, 0);
});

test("the queries have the thresholds of the design and no other", () => {
  const allowed = {
    "max-width": ["559.98", "820.98", "1099.98"], "min-width": ["560", "1100", "1400", "1700"],
    "max-height": ["480"], "min-height": ["480.02", "700", "860", "1200"]
  };
  for (const { query } of sizes) {
    for (const [, name, px] of query.matchAll(/\(([a-z-]+): ([\d.]+)px\)/g)) assert.ok(allowed[name]?.includes(px), query);
  }
});

test("the bar is at the bottom on a phone and a tablet in portrait, a rail elsewhere", () => {
  const bar = (width, height) => rules(width, height).includes(".vpn { flex-direction: column-reverse; }");
  for (const size of [[320, 568], [390, 844], [768, 1024], [820, 1180], [550, 298]]) assert.ok(bar(...size), size);
  for (const size of [[844, 390], [667, 375], [821, 1180], [900, 596], [1100, 596], [1920, 1080]]) assert.ok(!bar(...size), size);
});

test("the names of the pages and the status are written wherever the window is not the default one", () => {
  for (const size of [[320, 568], [844, 390], [900, 596], [1100, 700], [1519, 784], [2560, 1440]]) {
    assert.match(rules(...size), /\.side a::after \{ content: attr\(aria-label\)/, size);
    assert.match(rules(...size), /\.side \.dot::after \{ content: attr\(aria-label\)/, size);
    assert.match(rules(...size), /\.tip, tr:has\(:focus-visible\) \+ \.tip \{ display: (table-row|block)/, size);
  }
});

// Its element has the same text or aria-label, which app.css writes, or the row
// .tip under it does.
test("a tooltip never says something that is not in the page too", () => {
  for (const name of stateNames) {
    const state = readState(name), { ui } = createStore({ fetch() {}, changed() {} });
    for (const id of Object.keys(PAGES)) ui[id] = PAGES[id].init();
    ui.location.countries = [];
    for (const id of state.signedIn ? ["overview", "location", "apps", "settings"] : ["signin"]) {
      const html = frameHTML(state, ui, id) + mainHTML(state, ui, id);
      for (const [tag, title] of html.matchAll(/<[a-z]+[^>]* title="([^"]*)"[^>]*>/g)) {
        const rest = html.slice(html.indexOf(tag) + tag.length);
        assert.ok(tag.includes(`aria-label="${title}"`) || rest.split("</")[0].includes(title) || html.includes(`>${title}</td></tr>`), `${name}, ${id}: ${title}`);
      }
    }
  }
});

test("only texts change place, never a control: the keyboard follows the code", () => {
  const moved = [...css.matchAll(/^ *([^{}\n]*) \{[^{}\n]*\border: /gm)].flatMap(([, selectors]) => selectors.split(", "));
  assert.deepEqual([...new Set(moved)].sort(), ['.grid2 .tested', '.top > .provider', '.top > [data-region="current"]']);
});

test("the page scrolls by itself only: nothing scrolls it to an element", () => {
  for (const file of readdirSync(UI).filter((f) => f.endsWith(".js"))) {
    assert.doesNotMatch(readFileSync(new URL(file, UI), "utf8"), /\.scrollIntoView\(/, file);
  }
});

test("the window uses the whole screen of a phone, and keeps its content off the edges", () => {
  assert.match(readFileSync(new URL("index.html", UI), "utf8"), /name="viewport" content="[^"]*viewport-fit=cover"/);
  for (const side of ["top", "bottom", "left", "right"]) assert.ok(sizes.some((b) => b.rules.includes(`env(safe-area-inset-${side})`)), side);
  assert.match(css, /^:root \{\n  color-scheme: light;/m);
  assert.match(css, /^:root\.dark \{\n  color-scheme: dark;/m);
});
