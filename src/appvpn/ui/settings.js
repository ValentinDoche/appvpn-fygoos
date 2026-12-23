// Settings: the account, the options, the diagnostics and the version. The
// texts are those of design/COPY.md, 3.8.
import { changeError, esc, fieldError, fileButton, header, icon, isFile, logo, notice, off, providerName, tokenHelp } from "./parts.js";
import { fileChosen, killSwitchOffDialog, signOutDialog } from "./dialog.js";

const REPOSITORY = "https://github.com/ValentinDoche/appvpn-fygoos";
const COPIED_FOR = 3000;
const NOT_DOWNLOADED = "The diagnostics could not be downloaded. Try again.";

// refused: the provider does not take the saved token any more.
const refused = (state) => state.status.code === "bad_credentials" && !isFile(state);

// ---------- Cards ----------

function card(name, title, body, kind = "") {
  return `<section class="card setcard${kind}" aria-labelledby="${name}-title" data-region="${name}">` +
    `<h2 class="lbl" id="${name}-title">${title}</h2>${body}</section>`;
}

// cut is a text that may be too long for its line: the title has it whole.
const cut = (tag, attrs, text) => `<${tag}${attrs} title="${esc(text)}">${esc(text)}</${tag}>`;

function accountCard(state, ui) {
  if (ui.settings.editing && !isFile(state)) return card("account", "Account", tokenForm(state, ui));
  const { tokenEnd, fileName } = state.account || {};
  const [saved, change] = isFile(state)
    ? [fileName || "File saved", fileButton(ui)]
    : [tokenEnd ? "Token ending in " + tokenEnd : "Token saved",
      `<button type="button" class="btn" data-action="update-token" data-key="update-token"${off(ui)}>Update token</button>`];
  return card("account", "Account", `<div class="line">${logo(state.provider, providerName(state), 32)}` +
    `<div class="grow who">${cut("b", "", providerName(state))}${cut("span", ' class="muted small"', saved)}</div>${change}` +
    `<button type="button" class="btn danger-text" data-action="signout" data-key="signout"${off(ui)}>Sign out</button></div>`);
}

// What is typed stays in the field: it is never in ui, nor in this HTML.
function tokenForm(state, ui) {
  const { saving, tokenError } = ui.settings, help = tokenHelp(state.provider);
  return '<form class="field" data-action="save-token" novalidate><label for="new-token">New access token</label>' +
    '<div class="line"><input class="input grow" id="new-token" type="password" autocomplete="off" spellcheck="false" data-action="new-token" data-key="new-token" ' +
    `aria-describedby="${tokenError ? "token-error " : ""}token-help"${tokenError ? ' aria-invalid="true"' : ""}${saving ? " readonly" : ""}>` +
    `<button type="submit" class="btn primary" data-key="save-token"${saving ? " disabled" : off(ui)}>` +
    `${saving ? '<span class="busy spin" aria-hidden="true"></span>Checking…' : "Save"}</button>` +
    `<button type="button" class="btn" data-action="cancel-token" data-key="cancel-token"${saving ? " disabled" : ""}>Cancel</button></div>` +
    (saving ? '<span class="sr" data-live="polite">Checking the new token</span>' : "") + fieldError("token-error", tokenError) +
    `<p class="help" id="token-help">Your apps and location stay the same.${help ? " " + help : ""}</p></form>`;
}

function option(ui, key, title, text, on, locked = false) {
  return `<div class="setting"><div class="grow"><b id="${key}-label">${title}</b><span class="muted" id="${key}-text">${text}</span></div>` +
    `<button type="button" class="switch" role="switch" aria-checked="${!!on}" aria-labelledby="${key}-label" aria-describedby="${key}-text" ` +
    `data-action="${key}" data-key="${key}"${locked ? " disabled" : off(ui)}></button></div>`;
}

// killSwitchOff says where the apps are, or would be, without the kill switch.
function killSwitchOff(state) {
  const chosen = state.apps.filter((a) => a.selected || a.recovered), vpn = state.status.state;
  if (!chosen.length) return "The kill switch is off. If the VPN drops, the apps you choose later will use your home connection.";
  if (vpn === "connected") return "The kill switch is off. If the VPN drops, the apps that use it will use your home connection.";
  if (vpn === "connecting") return "The VPN is connecting and the kill switch is off. The apps that use it may use your home connection.";
  return "The kill switch is off and the VPN is down. " + (chosen.some((a) => a.running)
    ? "The apps that use it are on your home connection now." : "Your chosen apps will use your home connection if they start now.");
}

function protectionCard(state, ui) {
  const warning = state.killSwitch ? "" : notice(killSwitchOff(state), { tone: "warn" });
  return card("protection", "Protection", warning +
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
      await ctx.send("signin", { provider: ctx.state.provider, token });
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
      "replace-file": fileChosen
    },
    submit: { "save-token"(el, ctx) { saveToken(el, ctx); } }
  }
};
