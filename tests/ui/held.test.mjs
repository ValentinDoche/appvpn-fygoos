// The daemon answers the last state while a change holds its lock, then an error: the
// window must not trust an old state for longer than if it had no answer at all.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { status } from "../../src/appvpn/ui/banner.js";
import { createStore } from "../../src/appvpn/ui/core.js";

const source = readFileSync(new URL("../../src/appvpn/view_linux.go", import.meta.url), "utf8");
const LIMIT = 1000 * Number(/^const heldLimit = (\d+) \* time\.Second$/m.exec(source)[1]);

const answer = { status: { state: "connected" }, protection: "protected", apps: [] };

// open starts the real store on a daemon whose lock is held from held (ms) to free.
// waits: as a daemon whose reads wait for the lock.
async function open(t, { held, free = Infinity, waits = false }) {
  t.mock.timers.enable({ apis: ["setTimeout", "setInterval", "Date"], now: 0 });
  const flush = async () => { for (let i = 0; i < 30; i++) await null; };
  const fetch = (path, { signal }) => {
    const now = Date.now(), taken = now >= held && now < free;
    if (taken && waits) {
      return new Promise((resolve, reject) => {
        signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
        if (free !== Infinity) setTimeout(() => resolve({ ok: true, status: 200, json: async () => answer }), free - now);
      });
    }
    const ok = !taken || now - held < LIMIT;
    return Promise.resolve({ ok, status: ok ? 200 : 503, json: async () => ok ? answer : { error: "App VPN is not responding. Try again." } });
  };
  const store = createStore({ fetch, changed() {} });
  store.start();
  await flush();
  // at moves the clock, and returns when the state became stale, if it did.
  const at = async (ms) => {
    let stale = null;
    while (Date.now() < ms) {
      t.mock.timers.tick(100);
      await flush();
      if (store.ui.stale) stale ??= Date.now();
    }
    return stale;
  };
  return { store, at, end: () => t.mock.timers.reset() };
}

test("a state that nothing confirms is not green any more, 14 s after the lock was taken", async (t) => {
  const { store, at } = await open(t, { held: 4100 });
  assert.equal(await at(4000), null);
  assert.equal(status(store.state, store.ui).title, "Protected");
  await at(4100 + 14000);
  assert.equal(store.ui.stale, true);
  assert.equal(status(store.state, store.ui).title, "Status unknown");
  assert.equal(store.state.protection, "protected", "the last state is still there, as not trusted");
});

test("it is not trusted for longer than if the reads waited for the lock", async (t) => {
  for (let held = 4100; held <= 6000; held += 100) { // at any moment between two reads
    const stale = [];
    for (const waits of [false, true]) {
      const { at, end } = await open(t, { held, waits });
      stale.push(await at(held + 20000) - held);
      end();
    }
    const [now, before] = stale;
    assert.ok(now >= 7000 && now <= before, `held at ${held}: stale after ${now} ms, ${before} ms if the reads waited`);
  }
});

test("a command of a few seconds changes nothing in the window", async (t) => {
  for (const lasts of [200, 1000, 3000, 6000]) {
    for (let held = 4000; held <= 6000; held += 100) {
      const { at, end } = await open(t, { held, free: held + lasts });
      assert.equal(await at(held + 30000), null, `held at ${held} for ${lasts} ms`);
      end();
    }
  }
});

test("the state is trusted again at the first read after the change", async (t) => {
  const { store, at } = await open(t, { held: 4100, free: 24100 });
  await at(24000);
  assert.equal(store.ui.stale, true);
  await at(24100 + 2100);
  assert.equal(store.ui.stale, false);
});
