// One confirmation dialog, on the native <dialog> of index.html: what is behind
// is inert and Escape cancels.
//
//   const done = await ctx.confirm((state, ui) => ({
//     title: "Turn off the kill switch?",
//     body: "<p>...</p>",     // HTML: use esc
//     ok: "Turn off",         // the button that acts
//     danger: true
//   }), () => ctx.send("options", { killSwitch: false }));
//
// The content is made again at each refresh, so it can follow the state; null
// closes the dialog (nothing left to confirm). While run works both buttons are
// disabled; its error stays in the dialog. It resolves to true when run worked,
// false when cancelled.

import { esc, icon } from "./parts.js";
import { focusLater, patch, settle } from "./render.js";

// dialogHTML is the inside of the dialog.
export function dialogHTML(content, { running = false, error = "" } = {}) {
  const off = running ? " disabled" : "";
  return `<div class="dlgbox"><h2 id="dialog-title" data-region="title">${esc(content.title)}</h2>` +
    `<div class="dlgtext" id="dialog-text" data-region="text">${content.body}</div>` +
    // The live regions of the window are inert behind the dialog: it has its own.
    `<div class="dlgerror" role="alert" data-region="error">${error ? `<div class="notice">${icon("warning", 18)}<p>${esc(error)}</p></div>` : ""}</div>` +
    `<div class="dlgbtns" data-region="buttons"><button type="button" class="btn" data-key="dialog-cancel" autofocus${off}>Cancel</button>` +
    `<button type="button" class="btn ${content.danger ? "danger" : "primary"}" data-key="dialog-ok"${off}>${esc(content.ok)}</button></div></div>`;
}

// createDialog drives the <dialog> el. closed is called after each one.
export function createDialog(el, store, closed) {
  let open = null; // { content, run, resolve, opener, running, error }

  function update() {
    if (!open) return;
    const content = typeof open.content === "function" ? open.content(store.state, store.ui) : open.content;
    if (content) patch(el, dialogHTML(content, open));
    else if (!open.running) return finish(false);
    settle(el, el.querySelector('[data-key="dialog-cancel"]'));
  }

  function finish(done) {
    const { resolve, opener } = open;
    open = null;
    if (el.open) el.close();
    focusLater(opener);
    closed();
    resolve(done);
  }

  async function act() {
    const mine = open;
    if (!mine || mine.running) return;
    Object.assign(mine, { running: true, error: "" });
    update();
    try {
      await mine.run();
      finish(true);
    } catch (e) {
      Object.assign(mine, { running: false, error: e.message });
      if (!el.open) el.showModal(); // a second Escape closes it whatever we say
      update();
    }
  }

  const cancel = () => { if (open && !open.running) finish(false); };
  el.addEventListener("cancel", (e) => { e.preventDefault(); cancel(); });
  el.addEventListener("close", () => { if (!el.open) cancel(); }); // not the next one, opened meanwhile
  el.addEventListener("click", (e) => {
    const key = e.target.closest("[data-key]")?.dataset.key;
    if (e.target === el || key === "dialog-cancel") cancel();
    else if (key === "dialog-ok") act();
  });

  function confirm(content, run) {
    if (open) return Promise.resolve(false);
    return new Promise((resolve) => {
      open = { content, run, resolve, opener: document.activeElement?.dataset.key, running: false, error: "" };
      update();
      if (open) el.showModal();
    });
  }

  return { confirm, update, isOpen: () => !!open };
}
