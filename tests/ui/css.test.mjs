// The sizes of the window (design/RESPONSIVE.md), as far as they can be checked
// without a browser: the queries of app.css, and what is known only by hovering.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFileSync, readdirSync } from "node:fs";
import { test } from "node:test";

import { PAGES, frameHTML, mainHTML } from "../../src/appvpn/ui/frame.js";
import { createStore } from "../../src/appvpn/ui/core.js";
import { reach } from "../../src/appvpn/ui/render.js";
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

// base is app.css without the queries of the sizes: all that the default window has.
const plain = (text) => text.replace(/\/\*.*?\*\//gs, "").replace(/\s+/g, " ").trim();
const base = plain(css.replace(/^@media ([^{]+) \{(?:\n.*?\n\}| [^\n]* \})$/gms, (block, query) => query.includes("prefers-reduced-motion") ? block : ""));

// split cuts a list of selectors, not the ones inside :has() or :is().
function split(selectors) {
  const list = [""];
  let depth = 0;
  for (const c of selectors) {
    depth += c === "(" ? 1 : c === ")" ? -1 : 0;
    if (c === "," && !depth) list.push(""); else list[list.length - 1] += c;
  }
  return list.map((s) => s.trim());
}

// value is what the last rule with exactly this selector gives at a size. It
// knows no specificity: it is for selectors that no stronger one overrides.
function value(width, height, selector, property) {
  let found;
  for (const [, selectors, body] of (base + plain(rules(width, height))).matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    if (!split(selectors).includes(selector)) continue;
    for (const line of body.split(";")) {
      const at = line.indexOf(":");
      if (line.slice(0, at).trim() === property) found = line.slice(at + 1).trim();
    }
  }
  return found;
}
const SMALL = [[320, 568], [390, 844], [550, 298], [559, 800], [560, 360], [768, 1024], [844, 390], [900, 596], [1099, 700]];
const PROBLEM = '.alerts.in[data-region="problem"]';

// To change the default window on purpose: run the comparison of 1100x596 again
// (design/RESPONSIVE.md, section 9, point 1), look at every difference, then
// write here the digest that the test prints.
const DEFAULT_WINDOW = "c0b418da0d5264c0da83b5d01866ffc973785c32d2f0d6495ac0e4c5775ce848";

test("the rules of the default window are the ones that were compared pixel by pixel", () => {
  const now = createHash("sha256").update(base).digest("hex");
  assert.equal(now, DEFAULT_WINDOW, "A rule of app.css outside the queries of the sizes changed, so the window at 1100x596 may look different. " +
    "If only another size should change, put the rule in its query. If it is on purpose, compare 1100x596 before and after again " +
    "(it was 0 pixel), then set DEFAULT_WINDOW to " + now);
});

test("under 1100 px every control answers on 44 px", () => {
  for (const [w, h] of SMALL) {
    const px = (selector, property) => { const v = value(w, h, selector, property); assert.match(v || "", /^\d+px$/, `${selector} ${property} at ${w}x${h}`); return parseInt(v); };
    for (const selector of [".btn", ".btn.lg", ".input", ".search", ".square", ".side a"]) assert.ok(px(selector, "height") >= 44, `${selector} at ${w}x${h}`);
    for (const selector of [".item", ".option", ".files li", ".cols .btn.lg"]) assert.ok(px(selector, "min-height") >= 44, `${selector} at ${w}x${h}`);
    assert.ok(px(".square", "width") >= 44);
    // Smaller ones have a zone around them.
    for (const [selector, size] of [[".switch", px(".switch", "height")], [".link", px(".link", "min-height")], [".says .link", px(".says .link", "min-height")]]) {
      const zone = value(w, h, selector + "::before", "inset") || "0", content = value(w, h, selector.split(" ").pop() + "::before", "content");
      assert.equal(content, '""', selector);
      assert.equal(value(w, h, selector.split(" ").pop() + "::before", "position"), "absolute", selector);
      assert.ok(size - 2 * parseInt(zone) >= 44, `${selector} at ${w}x${h}: ${size} and ${zone}`);
    }
    assert.ok(px(".switch", "width") >= 44);
  }
});

test("on a phone each app is on two levels: name and switch, then status and address", () => {
  for (const [w, h] of [[320, 568], [390, 844], [559, 800], [550, 298]]) {
    const get = (selector, property) => value(w, h, selector, property);
    assert.equal(get("tr", "display"), "grid");
    assert.equal(get("tr", "grid-template-columns"), "auto minmax(0, 1fr) 44px");
    assert.equal(get("tr > th:first-child", "grid-area"), "1 / 1 / auto / span 2");
    assert.equal(get("tr > td.r", "grid-area"), "1 / 3 / span 2");
    assert.equal(get("tr > td:nth-child(2)", "grid-area"), "2 / 1");
    assert.equal(get("tr > td:nth-child(3):not(.r)", "grid-area"), "2 / 2");
    assert.equal(get("table", "display"), "block");
    assert.equal(get("tbody", "display"), "block");
  }
  for (const [w, h] of [[560, 360], [844, 390], [1100, 596], [1920, 1080]]) assert.equal(value(w, h, "tr", "display"), undefined, w);
});

test("beside a rail, the columns of Apps have room for a chip, an address and a switch", () => {
  for (const [w, h] of [[560, 320], [560, 800], [700, 480], [900, 596]]) {
    // The widths were measured: 108 for "Not using VPN" without its padding, 105 for 255.255.255.255, 54 for "USE VPN".
    const cell = value(w, h, "table", "--cell"), [, low, high] = cell.match(/^clamp\((\d+)px, calc\(4\.3vw - 18px\), (\d+)px\)$/);
    assert.ok(Number(low) >= 6 && Number(high) >= Number(low));
    assert.equal(value(w, h, "td .chip", "padding"), "0 var(--cell)");
    const room = (selector, pattern) => Number(value(w, h, selector, "width").match(pattern)?.[1]);
    assert.ok(room(".c-status", /^max\(calc\((\d+)px \+ 4 \* var\(--cell\)\), 21vw\)$/) >= 109);
    assert.ok(room(".c-ip", /^max\(calc\((\d+)px \+ 2 \* var\(--cell\)\), 18vw\)$/) >= 105);
    assert.ok(room(".c-use", /^max\(calc\((\d+)px \+ var\(--cell\)\), 12vw\)$/) >= 66);
    assert.equal(value(w, h, ".c-app", "width"), "auto");
    assert.equal(value(w, h, "td.num", "overflow-wrap"), "normal");
    // The card does not hide its corners there.
    assert.equal(value(w, h, ".stack > .card.table", "overflow"), "visible");
    for (const [cell, corner] of [["first", "left"], ["last", "right"]]) assert.equal(value(w, h, `thead th:${cell}-child`, `border-top-${corner}-radius`), "calc(var(--r-l) - 1px)");
  }
});

test("the title of a page is never broken inside a word", () => {
  for (const [w, h] of SMALL) {
    assert.equal(value(w, h, ".main", "overflow-wrap"), "anywhere"); // what it would inherit
    assert.equal(value(w, h, ".top h1", "overflow-wrap"), "normal");
    assert.equal(value(w, h, ".top h1", "flex-shrink"), "0");
  }
});

test("the error of a change stays in sight, under the header, while the page scrolls", () => {
  const taller = '.main:has(> .top > .provider, > .top > [data-region="current"]:not(:empty)) ' + PROBLEM;
  const top = { "320x568": "60", "390x844": "60", "768x1024": "60", "900x596": "72", "1099x700": "72", "844x390": "0", "560x360": "0", "550x298": "0" };
  for (const [size, px] of Object.entries(top)) {
    const [w, h] = size.split("x").map(Number);
    assert.equal(value(w, h, PROBLEM, "position"), "sticky", size);
    assert.match(value(w, h, PROBLEM, "top"), new RegExp("^(calc\\()?" + px + "(px|$)"), size);
    // Two lines in the header of a phone, but no header there once the page scrolls in a low window.
    if (w < 560) assert.match(value(w, h, taller, "top"), h > 480 ? /^calc\(84px / : /^0$/, size);
    assert.match(value(w, h, `.main:has(${PROBLEM} > *)`, "scroll-padding-top"), h > 480 ? /^calc\(144px / : /^44px$/, size);
  }
});

test("on a phone the buttons of a form are under its field", () => {
  for (const selector of [".setcard .line > .input", ".setcard .qbt .line > .input"]) assert.equal(value(390, 844, selector, "flex-basis"), "100%");
});

// app.js needs a browser to run: these are read in its source.
test("a page opens at its top, and changing page is neither a navigation nor a step of the history", () => {
  const app = readFileSync(new URL("app.js", UI), "utf8"), draw = app.match(/^function draw\(\) \{\n(.*?)^\}/ms)[1];
  assert.match(draw, /patch\(main, html\);\n  if \(opens\) main\.scrollTop = 0;/);
  assert.match(app, /^  go$/m, "ctx.go");
  assert.match(app, /^function go\(id\) \{\n  history\.replaceState\(null, "", "#" \+ id\);.*\n  store\.show\(\);\n\}$/m);
  assert.match(app, /addEventListener\("hashchange", store\.show\)/, "an address changed from outside");
  const click = app.match(/closest\('a\[href\^="#"\]'\);\n(.*?)^\}\);/ms)[1];
  assert.match(click, /ctrlKey \|\| event\.metaKey \|\| event\.shiftKey \|\| event\.altKey\) return;/);
  assert.match(click, /event\.preventDefault\(\);\n  go\(link\.getAttribute\("href"\)\.slice\(1\)\);/);
  for (const file of readdirSync(UI).filter((f) => f.endsWith(".js"))) {
// The pages have an object named location too, always reached through ui or PAGES.
    const code = plain(readFileSync(new URL(file, UI), "utf8").replace(/^\s*\/\/.*$/gm, ""));
    assert.doesNotMatch(code, /(?<![\w.])((window|document|self|top|parent)\.)?location\.((hash|href|search|pathname) = |(replace|assign|reload)\()/, file);
    assert.doesNotMatch(code, /(window|document|self|top|parent)\.location = |history\.(pushState|go|back|forward)\(|window\.open\(/, file);
  }
});

test("the theme is known before the first paint, and the modules are asked for at once", () => {
  const page = readFileSync(new URL("index.html", UI), "utf8"), head = page.slice(0, page.indexOf("</head>"));
  assert.ok(head.includes('<script src="theme.js"></script>'), "neither a module, nor async, nor defer: these run after the first paint");
  assert.ok(head.indexOf("theme.js") < head.indexOf("app.css"), "after the style sheet, it would wait for it");
  const theme = readFileSync(new URL("theme.js", UI), "utf8");
  assert.doesNotMatch(theme, /^\s*(import|export)\b/m);
  const run = (parentTheme, browserDark) => {
    let dark = null;
    const window = {}, body = { getAttribute: () => parentTheme };
    const parent = parentTheme === null ? window : { document: { body } };
    new Function("window", "parent", "document", "matchMedia", "MutationObserver", theme)(window, parent,
      { documentElement: { classList: { toggle: (name, on) => { assert.equal(name, "dark"); dark = on; } } } },
      () => ({ matches: browserDark, addEventListener() {} }), class { observe() {} });
    return dark;
  };
  assert.deepEqual([run("dark", false), run("light", true), run(null, true), run(null, false)], [true, false, true, false]);

  const found = new Set(), walk = (file) => {
    for (const [, name] of readFileSync(new URL(file, UI), "utf8").matchAll(/^import\b[^"]*"\.\/([^"]+)";$/gm)) if (!found.has(name)) { found.add(name); walk(name); }
  };
  walk("app.js");
  assert.deepEqual([...head.matchAll(/<link rel="modulepreload" href="([^"]+)">/g)].map((m) => m[1]).sort(), [...found].sort());
});

test("a list is a stop of the keyboard only while it scrolls", () => {
  const list = (scrollHeight, overflowY, stop) => ({ scrollHeight, clientHeight: 100, overflowY, stop,
    setAttribute(name, v) { assert.deepEqual([name, v], ["tabindex", "0"]); this.stop = true; }, removeAttribute(name) { assert.equal(name, "tabindex"); this.stop = false; } });
  const focused = list(100, "auto", true);
  Object.assign(globalThis, { document: { activeElement: focused }, getComputedStyle: (el) => el });
  try {
    const run = (el) => { reach({ querySelectorAll: () => [el] }); return el.stop; };
    assert.equal(run(list(200, "auto", false)), true);
    assert.equal(run(list(100, "auto", true)), false, "it all fits");
    assert.equal(run(list(200, "visible", true)), false, "the page scrolls instead");
    assert.equal(run(focused), true, "the focus is not lost");
  } finally {
    delete globalThis.document;
    delete globalThis.getComputedStyle;
  }
  const app = readFileSync(new URL("app.js", UI), "utf8");
  assert.match(app, /^  reach\(main\);$/m);
  assert.match(app, /addEventListener\("resize", \(\) => reach\(app\)\)/);
});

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
