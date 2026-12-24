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
// or when the change is saved all the same (codes rules_failed, rules_remain:
// the state says it, and so do the notices of the window). False when cancelled.
//
// The dialogs of App VPN, to give to ctx.confirm as they are:
//   ctx.confirm(signOutDialog, () => ctx.send("signout"))
//   ctx.confirm(killSwitchOffDialog, () => ctx.send("options", { killSwitch: false }))
//   replaceFile(ctx, file)   asks, reads the file and sends it
//   fileChosen               the same, for the "change" of a fileButton

import { FILES, count, esc, fileWord, icon, isBrand, isFile, notice, providerName, signKind, signWords } from "./parts.js";
import { focusLater, patch, settle } from "./render.js";

// ---------- The dialogs (design/COPY.md, 3.9) ----------

// Stopped apps count, since they will start one day, and so do the ones to
// choose again.
const chosen = (state) => state.apps.filter((a) => a.selected || a.recovered);

function names(apps) {
  const more = apps.length - 3;
  return `<b>${esc(apps.slice(0, 3).map((a) => a.title).join(", "))}${more > 0 ? ` and ${more} more` : ""}</b>`;
}

// signOutDialog says what is deleted: a file, a token, a key, a username and password.
export function signOutDialog(state) {
  if (!state?.signedIn) return null;
  const n = chosen(state).length, home = `${count(n, "app")} will use your home connection.`;
  const title = isFile(state) && !isBrand(state) ? `Remove your ${fileWord(state)}?` : `Sign out of ${providerName(state)}?`;
  const text = isFile(state) && !state.account?.username
    ? n ? `You are signed out, the file is deleted from the NAS and ${home}` : "You are signed out and the file is deleted from the NAS."
    : `${signWords(state)?.deleted || "You are signed out"}${n ? " and " + home : "."}`;
  return { title, body: `<p>${text}</p>`, ok: "Sign out", danger: true };
}

// killSwitchOffDialog follows the VPN: it may drop while the dialog is open.
export function killSwitchOffDialog(state) {
  if (!state?.signedIn || !state.killSwitch) return null;
  const apps = chosen(state), running = apps.filter((a) => a.running).length;
  const down = apps.length > 0 && state.status.state !== "connected";
  let body;
  if (!apps.length) {
    body = "<p>If the VPN drops, the apps you choose later will use your home connection.</p>";
  } else if (!down && apps.length === 1) {
    body = `<p>If the VPN drops, ${names(apps)} will use your home connection.</p>`;
  } else if (!down) {
    body = `<p>If the VPN drops, these apps will use your home connection:</p><p>${names(apps)}</p>`;
  } else if (running) {
    body = notice(`The VPN is down. Turning off the kill switch exposes ${count(running, "app")} now.`) +
      `<p>${names(apps)} will use your home connection until the VPN is back.</p>`;
  } else {
    body = notice("The VPN is down, but none of your chosen apps is running.", { tone: "warn" }) +
      `<p>${names(apps)} will use your home connection if ${apps.length === 1 ? "it starts" : "they start"} before the VPN is back.</p>`;
  }
  return { title: "Turn off the kill switch?", body, ok: down ? "Turn off now" : "Turn off", danger: true };
}

// replaceFileDialog: newName is the name of the file that was just chosen.
export function replaceFileDialog(state, newName) {
  if (!state?.signedIn || !isFile(state)) return null;
  return {
    title: `Replace ${state.account?.fileName || "your " + fileWord(state)}?`,
    body: `<p>The VPN reconnects with <b>${esc(newName)}</b> and the old file is deleted from the NAS. Your choice of apps stays the same.</p>` +
      (state.account?.username ? "<p>Your username and password stay the same. If you got new ones with this file, update them in Settings.</p>" : "") +
      `<p>Your apps ${state.killSwitch ? "have no internet access" : "may use your home connection"} until the VPN is connected.</p>`,
    ok: "Replace file"
  };
}

// replaceFile resolves as ctx.confirm. What is wrong with the file is said in
// the dialog.
export function replaceFile(ctx, file) {
  return ctx.confirm((state) => replaceFileDialog(state, file.name),
    async () => {
      const { provider } = ctx.state, kind = signKind(ctx.state);
      try {
        await ctx.send("signin", { provider, ...await readFile(file, kind) });
      } catch (e) {
        if (e.code === "login_needed") e.message += " Add them with Update password in Settings, then replace the file.";
        throw e;
      }
    });
}

export function fileChosen(input, ctx) {
  const file = input.files[0];
  input.value = ""; // the same file can be chosen again
  if (file) replaceFile(ctx, file);
}

// ---------- Reading a file ----------

// readFile resolves to what to send for a file of this kind (FILES), never kept
// by the window. It rejects with a sentence, before reading one that is too large.
export async function readFile(file, kind) {
  const { max, large, body } = FILES[kind];
  if (file.size > max) throw new Error(large);
  try {
    return body(await file.text(), file.name);
  } catch {
    throw new Error("This file could not be read. Choose it again.");
  }
}

// ---------- The <dialog> ----------

// dialogHTML is the inside of the dialog.
export function dialogHTML(content, { running = false, error = "" } = {}) {
  const off = running ? " disabled" : "";
  return `<div class="dlgbox"><h2 id="dialog-title" data-region="title">${esc(content.title)}</h2>` +
    `<div class="dlgtext" id="dialog-text" aria-live="polite" data-region="text">${content.body}</div>` +
    // The live regions of the window are inert behind the dialog: it has its own.
    `<div class="dlgerror" role="alert" data-region="error">${error ? `<div class="notice">${icon("warning", 18)}<p>${esc(error)}</p></div>` : ""}</div>` +
    `<div class="dlgbtns" data-region="buttons"><button type="button" class="btn" data-key="dialog-cancel" autofocus${off}>Cancel</button>` +
    `<button type="button" class="btn ${content.danger ? "danger" : "primary"}" data-key="dialog-ok"${off}>${running ? '<span class="busy spin" aria-hidden="true"></span>' : ""}${esc(content.ok)}</button></div></div>`;
}

// createDialog drives the <dialog> el. closed is called after each one.
export function createDialog(el, store, closed) {
  let open = null; // { content, run, resolve, opener, running, error }
  let pressedOutside = false;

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
    // It keeps the focus when the control that opened it was replaced meanwhile.
    if (el.contains(document.activeElement)) document.activeElement.blur();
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
      store.refresh(); // the change may be saved all the same
      if (e.code === "rules_failed" || e.code === "rules_remain") return finish(true);
      Object.assign(mine, { running: false, error: e.message });
      if (!el.open) el.showModal(); // a second Escape closes it whatever we say
      update();
    }
  }

  const cancel = () => { if (open && !open.running) finish(false); };
  el.addEventListener("cancel", (e) => { e.preventDefault(); cancel(); });
  el.addEventListener("close", () => { if (!el.open) cancel(); }); // not the next one, opened meanwhile
  // Text selected from the inside to the outside also ends with a click on el.
  el.addEventListener("pointerdown", (e) => { pressedOutside = e.target === el; });
  el.addEventListener("click", (e) => {
    const key = e.target.closest("[data-key]")?.dataset.key;
    if ((e.target === el && pressedOutside) || key === "dialog-cancel") cancel();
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
