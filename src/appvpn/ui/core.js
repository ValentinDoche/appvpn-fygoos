// The state of the NAS (GET api/state every 2 s), what the window adds to it
// (ui), and the changes (POST). Nothing here touches the page.

const EVERY = 2000; // between two reads of the state
const READ_TIMEOUT = 8000;
const CHANGE_TIMEOUT = 90000; // a leak test takes up to 40 s, a reconnection may ask the provider for a minute
const STALE_AFTER = 3; // reads failed in a row

// createStore returns the store. changed is called after each change of state
// or ui.
export function createStore({ fetch, changed, readTimeout = READ_TIMEOUT }) {
  const ui = {
    stale: false,      // App VPN does not answer: nothing in state can be trusted
    updatedAt: 0,      // when state was received (ms)
    forbidden: false,  // this user is not an admin
    loadFailed: false, // no state yet, and App VPN does not answer
    busy: false,       // a change is running (leak test excluded)
    testing: false,    // a leak test asked here is running
    error: "",         // of the last change, and its code
    errorCode: ""
  };
  const store = { state: null, ui, request, refresh, send, change, start };
  let failures = 0;
  let reading = null;        // the read in progress: one at a time
  let epoch = 0;             // changes when a POST starts or ends: a read from before says nothing
  let sent = 0, applied = 0; // POSTs, and the last one whose answer is shown
  const running = [];        // paths of the POSTs in progress
  let started = false, timer;

  // request resolves to the answer, read as json, text or blob. It rejects with
  // an Error that has the sentence of the server, status, code and retryAfter.
  async function request(path, body, { read = "json", timeout = CHANGE_TIMEOUT, abort = new AbortController() } = {}) {
    const limit = setTimeout(() => abort.abort(), timeout);
    try {
      const res = await fetch("api/" + path, {
        cache: "no-store", signal: abort.signal,
        ...(body === undefined ? {} : {
          method: "POST", body: JSON.stringify(body),
          headers: { "Content-Type": "application/json", "X-Requested-With": "appvpn" }
        })
      });
      if (res.ok) return await res[read]();
      const data = await res.json().catch(() => ({}));
      throw failure(data.error, res.status, data.code, data.retryAfter);
    } catch (e) {
      throw "status" in e ? e : failure();
    } finally {
      clearTimeout(limit);
    }
  }

  function failure(text, status = 0, code = "", retryAfter = 0) {
    return Object.assign(new Error(text || "App VPN is not responding. Try again."), { status, code, retryAfter });
  }

  function accept(state) {
    if (store.state && store.state.rulesFailed && !state.rulesFailed) ui.error = ui.errorCode = ""; // it was about these rules
    if (ui.errorCode === "tunnel_kept" && state.status?.state !== "connected") ui.error = ui.errorCode = ""; // no longer kept
    failures = 0;
    Object.assign(ui, { stale: false, forbidden: false, loadFailed: false, updatedAt: Date.now() });
    store.state = state;
  }

  // refresh reads the state now, instead of the read in progress if any.
  async function refresh() {
    clearTimeout(timer);
    if (reading) reading.abort();
    const mine = reading = new AbortController(), from = epoch;
    let state, error;
    try {
      state = await request("state", undefined, { abort: mine, timeout: readTimeout });
    } catch (e) {
      error = e;
    }
    if (mine !== reading) return; // a newer read replaced this one
    reading = null;
    if (from === epoch) {
      if (state) {
        accept(state);
      } else if (error.status === 403) {
        store.state = null;
        ui.forbidden = true;
      } else {
        failures++;
        ui.stale = failures >= STALE_AFTER;
        ui.loadFailed = !store.state;
      }
      changed();
    }
    if (started) timer = setTimeout(refresh, EVERY);
  }

  function setRunning() {
    ui.busy = running.some((p) => p !== "leaktest");
    ui.testing = running.includes("leaktest");
    changed();
  }

  // send POSTs a change and shows the state it answers. It rejects as request.
  async function send(path, body = {}) {
    const mine = ++sent;
    epoch++;
    running.push(path);
    setRunning();
    try {
      const state = await request(path, body);
      if (mine > applied) {
        applied = mine;
        accept(state);
      } else {
        setTimeout(refresh); // the answer to a later change is shown already
      }
    } finally {
      epoch++;
      running.splice(running.indexOf(path), 1);
      setRunning();
    }
  }

  // change is send with its error in ui.error. True when it worked.
  async function change(path, body) {
    ui.error = ui.errorCode = "";
    try {
      await send(path, body);
      return true;
    } catch (e) {
      ui.error = e.message;
      ui.errorCode = e.code;
      changed();
      refresh(); // the change may be saved all the same
      return false;
    }
  }

  function start() {
    started = true;
    return refresh();
  }

  return store;
}
