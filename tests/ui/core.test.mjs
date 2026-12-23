// The order of the answers: what is shown is always the newest state.
import assert from "node:assert/strict";
import { test } from "node:test";

import { createStore } from "../../src/appvpn/ui/core.js";

// state is the least that counts as one.
const state = (more = {}) => ({ status: { state: "connected" }, apps: [], ...more });

// server lets the test answer each request when it wants.
function server(options = {}) {
  const requests = [];
  const fetch = (path, { method = "GET", signal }) => new Promise((resolve, reject) => {
    const answer = (status, body) => resolve({ ok: status === 200, status, json: async () => body });
    signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")));
    requests.push({ path, method, signal, answer, fail: () => reject(new TypeError("network")) });
  });
  const store = createStore({ fetch, changed() {}, ...options });
  return { store, requests };
}

test("only one read at a time: the newer replaces the older", async () => {
  const { store, requests } = server();
  const first = store.refresh(), second = store.refresh();
  assert.ok(requests[0].signal.aborted);
  requests[1].answer(200, state({ n: 2 }));
  await Promise.all([first, second]);
  assert.equal(store.state.n, 2);
  assert.equal(store.ui.loadFailed, false);
});

test("a read from before a change never replaces its answer", async () => {
  const { store, requests } = server();
  const read = store.refresh(), change = store.change("apps", {});
  assert.equal(store.ui.busy, true);
  requests[1].answer(200, state({ n: "new" }));
  assert.equal(await change, true);
  requests[0].answer(200, state({ n: "old" }));
  await read;
  assert.equal(store.state.n, "new");
  assert.equal(store.ui.busy, false);
});

test("a read started during a change and answered after it is dropped", async () => {
  const { store, requests } = server();
  const change = store.change("apps", {}), read = store.refresh();
  requests[0].answer(200, state({ n: "new" }));
  await change;
  requests[1].answer(200, state({ n: "old" }));
  await read;
  assert.equal(store.state.n, "new");
});

test("the answer to an older change does not hide the newer one", async () => {
  const { store, requests } = server();
  const leaktest = store.change("leaktest"), options = store.change("options", {});
  assert.deepEqual([store.ui.testing, store.ui.busy], [true, true]);
  requests[1].answer(200, state({ n: "options" }));
  await options;
  assert.deepEqual([store.ui.testing, store.ui.busy], [true, false]);
  requests[0].answer(200, state({ n: "leaktest" }));
  await leaktest;
  assert.equal(store.state.n, "options");
  await new Promise((done) => setTimeout(done, 5));
  assert.equal(requests.length, 3, "the state is read again");
});

test("a refused change gives its sentence, code and delay", async () => {
  const { store, requests } = server();
  const refusal = { error: "No.", code: "rate_limited", retryAfter: 60 };
  const change = store.change("signin", {});
  requests[0].answer(400, refusal);
  assert.equal(await change, false);
  assert.deepEqual([store.ui.error, store.ui.errorCode, store.ui.busy], ["No.", "rate_limited", false]);
  const send = store.send("signin", {});
  requests.at(-1).answer(400, refusal);
  await assert.rejects(send, { message: "No.", code: "rate_limited", retryAfter: 60, status: 400 });
});

test("three reads in a row without an answer make the state stale, one answer is enough to trust it", async () => {
  const { store, requests } = server();
  const read = async (reply) => { const r = store.refresh(); reply(requests.at(-1)); await r; };
  await read((r) => r.fail());
  assert.equal(store.ui.loadFailed, true);
  await read((r) => r.answer(200, state({ n: 1 })));
  assert.equal(store.ui.loadFailed, false);
  for (const stale of [false, false, true]) {
    await read((r) => r.fail());
    assert.equal(store.ui.stale, stale);
  }
  assert.equal(store.state.n, 1);
  await read((r) => r.answer(200, state({ n: 2 })));
  assert.equal(store.ui.stale, false);
});

test("a read that never ends counts as no answer", async () => {
  const { store } = server({ readTimeout: 5 });
  await store.refresh();
  assert.equal(store.ui.loadFailed, true);
});

test("a refused read forgets the state", async () => {
  const { store, requests } = server();
  let read = store.refresh();
  requests[0].answer(200, state({ n: 1 }));
  await read;
  read = store.refresh();
  requests[1].answer(403, { error: "Open App VPN from the FygoOS desktop, as an admin." });
  await read;
  assert.deepEqual([store.state, store.ui.forbidden], [null, true]);
});

test("the connection is said to be kept only while it is there", async () => {
  const { store, requests } = server();
  const change = store.change("reconnect");
  requests[0].answer(502, { error: "Your current connection is kept.", code: "tunnel_kept" });
  assert.equal(await change, false);
  const read = async (word) => { const r = store.refresh(); requests.at(-1).answer(200, state({ status: { state: word } })); await r; };
  await read("connected");
  assert.equal(store.ui.error, "Your current connection is kept.");
  await read("error");
  assert.equal(store.ui.error, "");
});

// drawn is a window that throws on a state marked bad. seen: what it shows.
function drawn(t) {
  t.mock.method(console, "error", () => {});
  t.mock.timers.enable({ apis: ["setTimeout", "setInterval", "Date"], now: 1e12 });
  const seen = {}, all = {};
  Object.assign(all, server({ changed() {
    const { state: s, ui } = all.store ?? {};
    if (s?.bad) throw new TypeError("cannot draw");
    Object.assign(seen, { n: s?.n, stale: ui?.stale, loadFailed: ui?.loadFailed });
  } }));
  const flush = async () => { for (let i = 0; i < 20; i++) await null; };
  const answer = async (...args) => { all.requests.at(-1).answer(...args); await flush(); };
  const pass = async (ms) => { t.mock.timers.tick(ms); await flush(); };
  return { ...all, seen, answer, pass };
}

test("an answer that is not a state counts as no answer, and the reads go on", async (t) => {
  const { store, requests, seen, answer, pass } = drawn(t);
  store.start();
  await answer(200, state({ n: 1 }));
  for (const [i, body] of [{ code: 401 }, null, { status: null, apps: [] }].entries()) {
    await pass(2000);
    assert.equal(requests.length, i + 2);
    await answer(200, body);
  }
  assert.deepEqual(seen, { n: 1, stale: true, loadFailed: false });
  await pass(2000);
  await answer(200, state({ n: 2 }));
  assert.deepEqual(seen, { n: 2, stale: false, loadFailed: false });
});

test("a state that can't be drawn leaves the last one, not trusted, and the reads go on", async (t) => {
  const { store, requests, seen, answer, pass } = drawn(t);
  store.start();
  await answer(200, state({ n: 1 }));
  await pass(2000);
  await answer(200, state({ n: 2, bad: true }));
  assert.deepEqual(seen, { n: 1, stale: true, loadFailed: false });
  assert.equal(store.ui.updatedAt, 1e12, "the age is the one of the state shown");
  await pass(2000);
  assert.equal(requests.length, 3);
  await answer(200, state({ n: 3 }));
  assert.deepEqual(seen, { n: 3, stale: false, loadFailed: false });
});

test("a first state that can't be drawn says to try again", async (t) => {
  const { store, requests, seen, answer, pass } = drawn(t);
  store.start();
  await answer(200, state({ bad: true }));
  assert.equal(seen.loadFailed, true);
  await pass(2000);
  assert.equal(requests.length, 2);
});

test("a change answered with something else is an error", async () => {
  const { store, requests } = server();
  const change = store.change("apps", {});
  requests[0].answer(200, null);
  assert.equal(await change, false);
  assert.equal(store.ui.error, "App VPN is not responding. Try again.");
});

test("a state older than 10 s is not trusted, even when no read failed yet", async (t) => {
  const { store, requests, seen, answer, pass } = drawn(t);
  store.start();
  await answer(200, state({ n: 1 }));
  for (let s = 0; s < 9.5; s += 0.5) await pass(500); // the second read hangs
  assert.deepEqual([seen.stale, requests.length], [false, 2]);
  await pass(500);
  assert.equal(seen.stale, true);
  for (let s = 0; s < 4; s += 0.5) await pass(500); // a failed read does not make it trusted again
  assert.deepEqual([seen.stale, requests.length], [true, 3]);
  await answer(200, state({ n: 2 }));
  assert.deepEqual(seen, { n: 2, stale: false, loadFailed: false });
});
