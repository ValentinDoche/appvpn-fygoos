// Settings: the account, the options, the diagnostics and the version. The
// texts are those of design/COPY.md, 3.8.
import { changeError, esc, fieldError, header, icon, isFile, notice } from "./parts.js";
import { killSwitchOffDialog, replaceFile, signOutDialog } from "./dialog.js";

const REPOSITORY = "https://github.com/ValentinDoche/appvpn-fygoos";
const COPIED_FOR = 3000;
const NOT_DOWNLOADED = "The diagnostics could not be downloaded. Try again.";

// refused: NordVPN does not take the saved token any more.
const refused = (state) => state.status.code === "bad_credentials" && !isFile(state);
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
      `${off}>Replace file</label>`]
    : ["N", "NordVPN", tokenEnd ? "Token ending in " + tokenEnd : "Token saved",
      `<button type="button" class="btn" data-action="update-token" data-key="update-token"${off}>Update token</button>`];
  return card("account", "Account", `<div class="line"><span class="mono" aria-hidden="true">${mono}</span>` +
    `<div class="grow who"><b>${name}</b><span class="muted small">${esc(saved)}</span></div>${change}` +
    `<button type="button" class="btn danger-text" data-action="signout" data-key="signout"${off}>Sign out</button></div>`);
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

// ---------- Actions ----------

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
      const kept = e.code === "bad_credentials" && ctx.state && !refused(ctx.state);
      mine.tokenError = e.message + (kept ? " Your current token is still in use." : "");
      ctx.refresh(); // without an answer, it may be saved all the same
    }
    mine.saving = false;
  } else {
    mine.tokenError = "Paste your access token.";
  }
  ctx.render();
  focusBack(mine.editing ? "new-token" : "update-token", ["save-token"]);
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
  init: () => ({ editing: false, saving: false, tokenError: "", diagError: "", copied: null }),
  enter(ctx) {
    ctx.ui.settings = settings.init(); // a new object: what still runs belongs to the old one
    ctx.ui.settings.editing = refused(ctx.state); // the banner sends here to update it
    ctx.render();
    if (ctx.ui.settings.editing) focusBack("new-token");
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
      signout(el, ctx) { ctx.confirm(signOutDialog, () => ctx.send("signout")); },
      killSwitch(el, ctx) {
        if (ctx.state.killSwitch) ctx.confirm(killSwitchOffDialog, () => ctx.send("options", { killSwitch: false }));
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
    change: {
      "replace-file"(el, ctx) {
        const file = el.files[0];
        el.value = ""; // the same file can be chosen again
        if (file) replaceFile(ctx, file);
      }
    },
    submit: { "save-token"(el, ctx) { saveToken(el, ctx); } }
  }
};
