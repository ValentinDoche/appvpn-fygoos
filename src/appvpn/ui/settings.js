// Settings: the account, the options, the diagnostics and the version. The
// texts are those of design/COPY.md, 3.8 and 3.9.
import { changeError, count, esc, fieldError, header, icon, isFile, notice } from "./parts.js";

const REPOSITORY = "https://github.com/ValentinDoche/appvpn-fygoos";
const MAX_FILE = 32768; // as in the server
const COPIED_FOR = 3000;
const NOT_DOWNLOADED = "The diagnostics could not be downloaded. Try again.";

const connected = (state) => state.status.state === "connected";

// ---------- Cards ----------

function card(name, title, body, kind = "") {
  return `<section class="card setcard${kind}" aria-labelledby="${name}-title" data-region="${name}">` +
    `<h2 class="lbl" id="${name}-title">${title}</h2>${body}</section>`;
}

function accountCard(state, ui) {
  if (ui.settings.editing && !isFile(state)) return card("account", "Account", tokenForm(ui));
  const off = ui.busy ? " disabled" : "", { tokenEnd, fileName } = state.account || {};
  const [mono, name, saved, change] = isFile(state)
    ? ["WG", "WireGuard file", fileName || "File saved",
      '<label class="btn"><input type="file" class="sr" accept=".conf,text/plain" data-action="replace-file" data-key="replace-file"' +
      `${ui.settings.fileError ? ' aria-describedby="file-error"' : ""}${off}>Replace file</label>`]
    : ["N", "NordVPN", tokenEnd ? "Token ending in " + tokenEnd : "Token saved",
      `<button type="button" class="btn" data-action="update-token" data-key="update-token"${off}>Update token</button>`];
  return card("account", "Account", `<div class="line"><span class="mono" aria-hidden="true">${mono}</span>` +
    `<div class="grow who"><b>${name}</b><span class="muted small">${esc(saved)}</span></div>${change}` +
    `<button type="button" class="btn danger-text" data-action="signout" data-key="signout"${off}>Sign out</button></div>` +
    fieldError("file-error", ui.settings.fileError));
}

// What is typed stays in the field: it is never in ui, nor in this HTML.
function tokenForm(ui) {
  const { saving, tokenError } = ui.settings;
  return '<form class="field" data-action="save-token" novalidate><label for="new-token">New access token</label>' +
    '<div class="line"><input class="input grow" id="new-token" type="password" autocomplete="off" spellcheck="false" data-action="new-token" data-key="new-token" ' +
    `aria-describedby="${tokenError ? "token-error " : ""}token-help"${tokenError ? ' aria-invalid="true"' : ""}${saving ? " readonly" : ""}>` +
    `<button type="submit" class="btn primary" data-key="save-token"${ui.busy || saving ? " disabled" : ""}>` +
    `${saving ? '<span class="busy spin" aria-hidden="true"></span>Checking…' : "Save"}</button>` +
    `<button type="button" class="btn" data-action="cancel-token" data-key="cancel-token"${saving ? " disabled" : ""}>Cancel</button></div>` +
    (saving ? '<span class="sr" data-live="polite">Checking the new token</span>' : "") + fieldError("token-error", tokenError) +
    '<p class="help" id="token-help">Your apps and location stay the same. Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token.</p></form>';
}

function option(ui, key, title, text, on, locked = false) {
  return `<div class="setting"><div class="grow"><b id="${key}-label">${title}</b><span class="muted" id="${key}-text">${text}</span></div>` +
    `<button type="button" class="switch" role="switch" aria-checked="${!!on}" aria-labelledby="${key}-label" aria-describedby="${key}-text" ` +
    `data-action="${key}" data-key="${key}"${ui.busy || locked ? " disabled" : ""}></button></div>`;
}

function protectionCard(state, ui) {
  const off = state.killSwitch ? "" : notice(connected(state)
    ? "The kill switch is off. If the VPN drops, the apps that use it will use your home connection."
    : "The kill switch is off and the VPN is down. The apps that use it are on your home connection now.", { tone: "warn" });
  return card("protection", "Protection", off +
    option(ui, "killSwitch", "Kill switch", "Blocks internet access for the apps that use the VPN when it is down.", state.killSwitch) +
    option(ui, "blockIPv6", "Block IPv6", state.killSwitch ? "Always on while the kill switch is on." : "Stops the apps that use the VPN from using IPv6 outside it.",
      state.killSwitch || state.blockIPv6, state.killSwitch) +
    '<p class="muted small">App VPN connects by itself when it starts.</p>');
}

function diagnosticsCard(ui) {
  const { copied, diagError } = ui.settings;
  return card("diagnostics", "Diagnostics",
    '<p class="muted small">The report has the version, VPN state, chosen apps, network rules and last log lines. Your token, keys and home IP address are removed.</p>' +
    `<div class="line"><button type="button" class="btn copy" data-action="copy" data-key="copy">${copied ? icon("tick", 16) + "Copied" : "Copy diagnostics"}</button>` +
    '<button type="button" class="btn" data-action="download" data-key="download">Download diagnostics</button>' +
    `${copied ? '<span class="sr" data-live="polite">Diagnostics copied</span>' : ""}</div>` + fieldError("diagnostics-error", diagError));
}

function aboutCard(state) {
  const link = (key, url, text) => `<a class="link" href="${url}" target="_blank" rel="noopener noreferrer" data-key="${key}">${text}</a>`;
  return card("about", "About", `<div class="line"><b class="grow">App VPN ${esc(state.version)}</b>` +
    link("repository", REPOSITORY, "Repository") + link("releases", REPOSITORY + "/releases", "Release notes") +
    '</div><p class="muted small">Not affiliated with any VPN provider.</p>', " about");
}

// ---------- Dialogs ----------

// The apps that lose the protection: those chosen, stopped ones too since they
// will start one day, and those to choose again. Docker apps never had it.
const covered = (state) => state.apps.filter((a) => (a.selected || a.recovered) && !a.docker);

function names(apps) {
  const more = apps.length - 3;
  return "<b>" + apps.slice(0, 3).map((a) => esc(a.title)).join(", ") + (more > 0 ? ` and ${more} more` : "") + "</b>";
}

function signOutDialog(state) {
  if (!state?.signedIn) return null;
  const n = covered(state).length, apps = count(n, "app") + " will use your home connection.";
  const [title, text] = isFile(state)
    ? ["Remove your WireGuard file?", n ? "You are signed out, the file is deleted from the NAS and " + apps : "You are signed out and the file is deleted from the NAS."]
    : ["Sign out of NordVPN?", n ? "Your token is deleted from the NAS and " + apps : "Your token is deleted from the NAS."];
  return { title, body: `<p>${text}</p>`, ok: "Sign out", danger: true };
}

function killSwitchDialog(state) {
  if (!state?.signedIn || !state.killSwitch) return null;
  const apps = covered(state), now = apps.filter((a) => a.running).length;
  const dialog = (body, ok = "Turn off") => ({ title: "Turn off the kill switch?", body, ok, danger: true });
  if (!apps.length) return dialog("<p>If the VPN drops, the apps you choose later will use your home connection.</p>");
  if (connected(state)) return dialog(`<p>If the VPN drops, these apps will use your home connection:</p><p>${names(apps)}</p>`);
  return dialog(now
    ? notice(`The VPN is down. Turning off the kill switch exposes ${count(now, "app")} now.`) + `<p>${names(apps)} will use your home connection until the VPN is back.</p>`
    : notice("The VPN is down, but none of your chosen apps is running.", { tone: "warn" }) +
      `<p>${names(apps)} will use your home connection if ${apps.length === 1 ? "it starts" : "they start"} before the VPN is back.</p>`, "Turn off now");
}

function replaceDialog(state, old, name) {
  if (!state?.signedIn || !isFile(state)) return null;
  return {
    title: old ? `Replace ${old}?` : "Replace your WireGuard file?",
    body: `<p>The VPN reconnects with <b>${esc(name)}</b> and the old file is deleted from the NAS. Your choice of apps stays the same.</p>` +
      `<p>${state.killSwitch ? "Your apps have no internet access until the VPN is connected." : "Your apps may use your home connection until the VPN is connected."}</p>`,
    ok: "Replace file"
  };
}

// ---------- Actions ----------

// post is what a dialog runs. With these two codes the change is done: the
// dialog closes, and the notice under the header says what is left.
async function post(ctx, path, body) {
  try {
    await ctx.send(path, body);
  } catch (e) {
    if (e.status) await ctx.refresh();
    if (e.code !== "rules_failed" && e.code !== "rules_remain") throw e;
  }
}

const control = (key) => document.querySelector(`[data-key="${key}"]`);

// focusBack gives the focus to key, unless the user moved on meanwhile.
function focusBack(key, from = []) {
  const now = document.activeElement;
  if (document.hasFocus() && (!now || now === document.body || now.id === "main" || from.includes(now.dataset.key))) control(key)?.focus();
}

async function saveToken(form, ctx) {
  const mine = ctx.ui.settings, token = form.querySelector("input").value.trim();
  if (ctx.ui.busy) return;
  if (token) {
    Object.assign(mine, { saving: true, tokenError: "" });
    try {
      await ctx.send("signin", { provider: "nordvpn", token });
      const field = control("new-token");
      if (field) field.value = "";
      mine.editing = false;
    } catch (e) {
      mine.tokenError = e.message + (e.code === "bad_credentials" ? " Your current token is still in use." : "");
      ctx.refresh(); // without an answer, it may be saved all the same
    }
    mine.saving = false;
  } else {
    mine.tokenError = "Paste your access token.";
  }
  ctx.render();
  focusBack(mine.editing ? "new-token" : "update-token", ["save-token"]);
}

async function replaceFile(input, ctx) {
  const mine = ctx.ui.settings, file = input.files[0];
  if (!file) return;
  let conf = "";
  mine.fileError = "";
  if (file.size > MAX_FILE) {
    mine.fileError = "This file is too large for a WireGuard file. Choose another one.";
  } else {
    try {
      conf = await file.text();
    } catch {
      mine.fileError = "This file could not be read. Choose it again.";
    }
  }
  input.value = ""; // the same file can be chosen again
  ctx.render();
  if (mine.fileError || mine !== ctx.ui.settings) return;
  const old = ctx.state?.account?.fileName;
  await ctx.confirm((state) => replaceDialog(state, old, file.name),
    () => post(ctx, "signin", { provider: "wireguard", conf, confName: file.name }));
}

// diagnostics resolves to the report, or to nothing and shows why.
async function diagnostics(ctx, read) {
  ctx.ui.settings.diagError = "";
  ctx.render();
  try {
    return await ctx.request("diagnostics", {}, { read });
  } catch {
    diagnosticsFailed(ctx, NOT_DOWNLOADED);
  }
}

function diagnosticsFailed(ctx, text) {
  Object.assign(ctx.ui.settings, { diagError: text, copied: null });
  ctx.render();
}

async function download(ctx) {
  const blob = await diagnostics(ctx, "blob");
  if (!blob) return;
  const url = URL.createObjectURL(blob);
  Object.assign(document.createElement("a"), { href: url, download: "appvpn-diagnostics.txt" }).click();
  setTimeout(() => URL.revokeObjectURL(url), 10000);
}

async function copy(ctx) {
  const text = await diagnostics(ctx, "text"), mine = ctx.ui.settings;
  if (!text) return;
  if (!await toClipboard(text)) return diagnosticsFailed(ctx, "Can't copy here. Use Download diagnostics.");
  const copied = mine.copied = {}; // this copy: a later one starts its own 3 s
  ctx.render();
  setTimeout(() => {
    if (mine.copied !== copied) return;
    mine.copied = null;
    ctx.render();
  }, COPIED_FOR);
}

// The clipboard of the browser needs HTTPS, and FygoOS is often opened without.
async function toClipboard(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const focused = document.activeElement, area = document.createElement("textarea");
    Object.assign(area, { value: text, className: "sr", readOnly: true });
    document.body.append(area);
    try {
      area.select();
      return document.execCommand("copy");
    } catch {
      return false;
    } finally {
      area.remove();
      focused?.focus({ preventScroll: true });
    }
  }
}

export const settings = {
  title: "Settings",
  init: () => ({ editing: false, saving: false, tokenError: "", fileError: "", diagError: "", copied: null }),
  enter(ctx) {
    ctx.ui.settings = settings.init(); // a new object: what still runs belongs to the old one
    ctx.render();
  },
  render(state, ui) {
    // The notice under the header says it already.
    const error = ui.errorCode === "rules_failed" && state.rulesFailed ? "" : changeError(ui);
    return header("Settings") + `<div class="content"><div class="alerts in" data-region="problem">${error}</div>` +
      `<div class="settings"><div class="setcol">${accountCard(state, ui)}${protectionCard(state, ui)}</div>` +
      `<div class="setcol">${diagnosticsCard(ui)}${aboutCard(state)}</div></div></div>`;
  },
  on: {
    click: {
      "update-token"(el, ctx) {
        ctx.ui.settings.editing = true;
        ctx.render();
        control("new-token").focus();
      },
      "cancel-token"(el, ctx) {
        control("new-token").value = "";
        Object.assign(ctx.ui.settings, { editing: false, tokenError: "" });
        ctx.render();
        control("update-token").focus();
      },
      signout(el, ctx) { ctx.confirm(signOutDialog, () => post(ctx, "signout", {})); },
      killSwitch(el, ctx) {
        if (ctx.state.killSwitch) ctx.confirm(killSwitchDialog, () => post(ctx, "options", { killSwitch: false }));
        else ctx.change("options", { killSwitch: true });
      },
      blockIPv6(el, ctx) { ctx.change("options", { blockIPv6: !ctx.state.blockIPv6 }); },
      copy(el, ctx) { copy(ctx); },
      download(el, ctx) { download(ctx); }
    },
    input: {
      "new-token"(el, ctx) {
        if (!ctx.ui.settings.tokenError) return;
        ctx.ui.settings.tokenError = "";
        ctx.render();
      }
    },
    change: { "replace-file"(el, ctx) { replaceFile(el, ctx); } },
    submit: { "save-token"(el, ctx) { saveToken(el, ctx); } }
  }
};
