// App VPN window: starts the store, shows the page of the address, and sends
// its events to it. How to write a page: parts.js.
import { createStore } from "./core.js";
import { createDialog } from "./dialog.js";
import { PAGES, frameHTML, mainHTML, pageID, visit } from "./frame.js";
import { patch, reach, settle, speak, tick } from "./render.js";
import { followTheme } from "./theme.js";

const app = document.getElementById("app");
const store = createStore({ fetch: (...args) => fetch(...args), changed: draw });
const dialog = createDialog(document.getElementById("dialog"), store, store.show);
let page = null, visited = null; // shown now

const ctx = {
  get state() { return store.state; },
  ui: store.ui,
  request: store.request, refresh: store.refresh, send: store.send, change: store.change,
  render: store.show, confirm: dialog.confirm,
  go
};
for (const id of Object.keys(PAGES)) store.ui[id] = PAGES[id].init();

// go changes page. The browser is never asked to navigate, not even to a "#":
// the FygoOS mobile app reloaded the whole window. Nothing is added to the
// history either, so its back button leaves App VPN.
function go(id) {
  history.replaceState(null, "", "#" + id); // no hashchange event
  store.show();
}

// draw makes all the HTML first: when that fails, the window is not half new.
function draw() {
  const id = pageID(store.state, location.hash), now = visit(store.state, id), opens = now !== visited;
  if (opens) store.ui.error = store.ui.errorCode = "";
  const frame = frameHTML(store.state, store.ui, id), html = mainHTML(store.state, store.ui, id);
  page = id;
  visited = now;
  patch(app, frame);
  const main = document.getElementById("main");
  patch(main, html);
  if (opens) main.scrollTop = 0; // patch keeps the scroll, which is the one of the page before
  reach(main);
  speak(app);
  if (dialog.isOpen()) {
    tick(app);
    dialog.update();
  } else {
    settle(app, main);
  }
  if (opens && id && PAGES[id].enter) PAGES[id].enter(ctx);
}

for (const type of ["click", "input", "change", "submit", "keydown", "dragover", "dragleave", "drop"]) {
  app.addEventListener(type, (event) => {
    if (type === "submit") event.preventDefault();
    const el = event.target.closest("[data-action]");
    if (!el || el.disabled) return;
    if (type === "click" && el.dataset.action === "retry") return store.refresh();
    const on = page && PAGES[page].on[type], action = on && on[el.dataset.action];
    if (action) action(el, ctx, event);
  });
}
app.addEventListener("click", (event) => {
  const link = event.target.closest('a[href^="#"]');
  if (!link || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return; // another tab or window
  event.preventDefault();
  go(link.getAttribute("href").slice(1));
});
// A file dropped beside the drop zone must not open in the window.
for (const type of ["dragover", "drop"]) window.addEventListener(type, (event) => event.preventDefault());
window.addEventListener("hashchange", store.show); // an address typed, or changed from outside
window.addEventListener("resize", () => reach(app));
setInterval(() => tick(app), 1000);

followTheme();
store.show();
store.start();
