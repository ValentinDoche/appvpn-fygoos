// One confirmation dialog, on the native <dialog> of index.html: what is behind
// is inert and Escape cancels.
//
//   const done = await ctx.confirm((state, ui) => ({
//     title: "Turn off the kill switch?",
//     body: "<p>...</p>",     // HTML: use esc
//     ok: "Turn off",         // the button that acts
//     danger: true,
//     error: ""              // why it can't be done: ok is disabled then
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
//   replaceFile(ctx, files)  asks, reads the files and sends them
//   fileChosen               the same, for the "change" of a fileButton

import { count, esc, icon, notice } from "./parts.js";
import { FILES, FILE_ERRORS, fileWord, isBrand, isFile, providerName, signKind, signWords } from "./providers.js";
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

// replaceFileDialog: files are those just chosen. When they can't be used, it
// only says why. refused: the reason found by sortFiles or by the server.
export function replaceFileDialog(state, files, refused = "") {
  if (!state?.signedIn || !isFile(state)) return null;
  const kind = signKind(state), several = FILES[kind].others, error = refused || (several ? wrongFiles(files, kind, true) : "");
  const title = `Replace ${state.account?.fileName || "your " + fileWord(state)}?`, ok = "Replace file";
  if (error) return { title, body: `<p>Nothing has changed.${several ? " Choose the .ovpn file again, with the files that came with it." : ""}</p>`, ok, error };
  const main = mainFile(files, kind), others = files.filter((f) => f !== main);
  return {
    title,
    body: `<p>The VPN reconnects with <b>${esc(main.name)}</b> and the old file is deleted from the NAS. Your choice of apps stays the same.</p>` +
      (others.length ? `<p>Files that come with it: <b>${esc(others.map((f) => f.name).join(", "))}</b></p>` : "") +
      (state.account?.username ? "<p>Your username and password stay the same. If you got new ones with this file, update them in Settings.</p>" : "") +
      `<p>Your apps ${state.killSwitch ? "have no internet access" : "may use your home connection"} until the VPN is connected.</p>`,
    ok
  };
}

// replaceFile resolves as ctx.confirm. What is wrong with the files is said in
// the dialog.
export async function replaceFile(ctx, files) {
  let { refused } = await sortFiles(files, signKind(ctx.state));
  return ctx.confirm((state) => replaceFileDialog(state, files, refused),
    async () => {
      const { provider } = ctx.state, kind = signKind(ctx.state);
      try {
        await ctx.send("signin", { provider, ...await readFiles(files, kind) });
      } catch (e) {
        if (e.code === "login_needed") e.message += " Add them with Update password in Settings, then replace the file.";
        if (FILE_ERRORS.includes(e.code)) refused = e.message;
        throw e;
      }
    });
}

export function fileChosen(input, ctx) {
  const files = [...input.files];
  input.value = ""; // the same files can be chosen again
  return files.length ? replaceFile(ctx, files) : Promise.resolve(false);
}

// ---------- Reading files ----------

// mainFile is the VPN file among files, undefined without one.
function mainFile(files, kind) { return FILES[kind].others ? files.find(isMain) : files[0]; }
const isMain = (file) => /\.ovpn$/i.test(file.name);

// sortFiles keeps the files that can be of use, and says why it refused one
// (refused, "" when it did not). before: those chosen earlier. Beside a .ovpn
// file any name is kept: that file may give its certificates and keys any name.
export async function sortFiles(files, kind, before = []) {
  const { others, accept } = FILES[kind], zips = await Promise.all(files.map(isZip));
  const rest = files.filter((f, i) => !zips[i]), main = [...before, ...rest].some(isMain);
  const known = ({ name }) => accept.split(",").some((end) => name.toLowerCase().endsWith(end));
  const kept = others ? rest.filter((f) => main ? !/\.conf$/i.test(f.name) : known(f)) : rest;
  const bad = rest.find((f) => !kept.includes(f));
  return { files: kept, refused: zips.includes(true) ? "This is a ZIP file. Extract it, then choose the files inside."
    : bad ? `${bad.name} can't be used here. Choose a .ovpn file, and its .crt, .cer, .pem or .key files if it has some.` : "" };
}

// isZip also knows a ZIP file with another name, by its first bytes. A file that
// can't be read is not one: readFiles says it.
async function isZip(file) {
  if (/\.zip$/i.test(file.name)) return true;
  try {
    const [p, k, a, b] = new Uint8Array(await file.slice(0, 4).arrayBuffer());
    return p === 0x50 && k === 0x4b && (a === 3 && b === 4 || a === 5 && b === 6); // the second: an empty one
  } catch {
    return false;
  }
}

// wrongFiles is why these files can't be sent, "" when they can. complete: the
// user has finished choosing.
export function wrongFiles(files, kind, complete = false) {
  const { max, large, others: most, empty } = FILES[kind], main = mainFile(files, kind), others = files.filter((f) => f !== main);
  if (!files.length) return complete ? empty : "";
  if (others.some(isMain)) return "Choose only one .ovpn file.";
  if (main?.size > max) return large;
  const big = others.find((f) => f.size > max);
  if (big) return `${big.name} is too large. A certificate or key file has 64 KB at most.`;
  if (complete && !main) return "Choose the .ovpn file too.";
  return others.length > most ? `Choose ${most} files at most with the .ovpn file.` : "";
}

// readFiles resolves to what to send for files of this kind (FILES), never kept
// by the window. It rejects with a sentence, before reading any when one is wrong.
export async function readFiles(files, kind) {
  const wrong = wrongFiles(files, kind, true);
  if (wrong) throw new Error(wrong);
  const main = mainFile(files, kind);
  const read = async (file) => {
    try {
      return { name: file.name, text: await file.text() };
    } catch {
      throw new Error(files.length > 1 ? `${file.name} could not be read. Choose it again.` : "This file could not be read. Choose it again.");
    }
  };
  const { text, name } = await read(main);
  return FILES[kind].body(text, name, await Promise.all(files.filter((f) => f !== main).map(read)));
}

// ---------- The <dialog> ----------

// dialogHTML is the inside of the dialog.
export function dialogHTML(content, { running = false, error = "" } = {}) {
  error ||= content.error;
  const off = running ? " disabled" : "";
  return `<div class="dlgbox"><h2 id="dialog-title" data-region="title">${esc(content.title)}</h2>` +
    `<div class="dlgtext" id="dialog-text" aria-live="polite" data-region="text">${content.body}</div>` +
    // The live regions of the window are inert behind the dialog: it has its own.
    `<div class="dlgerror" role="alert" data-region="error">${error ? `<div class="notice">${icon("warning", 18)}<p>${esc(error)}</p></div>` : ""}</div>` +
    `<div class="dlgbtns" data-region="buttons"><button type="button" class="btn" data-key="dialog-cancel" autofocus${off}>Cancel</button>` +
    `<button type="button" class="btn ${content.danger ? "danger" : "primary"}" data-key="dialog-ok"${content.error ? " disabled" : off}>${running ? '<span class="busy spin" aria-hidden="true"></span>' : ""}${esc(content.ok)}</button></div></div>`;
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
      // The button that acts may stay disabled: it would keep the focus waiting.
      if (open === mine && el.querySelector('[data-key="dialog-ok"]').disabled) {
        focusLater("dialog-cancel");
        settle(el);
      }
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
