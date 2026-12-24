// Settings: the account, the options, the diagnostics and the version. The
// texts are those of design/COPY.md, 3.8.
import {
  SECRETS, badSecret, changeError, esc, fieldError, fileButton, hasLogin, header, icon, isBrand, isFile, loginInputs, logo, notice, off, providerName, readLogin,
  readSecret, secretInput, signKind, signWords
} from "./parts.js";
import { fileChosen, killSwitchOffDialog, signOutDialog } from "./dialog.js";

const REPOSITORY = "https://github.com/ValentinDoche/appvpn-fygoos";
const COPIED_FOR = 3000;
const SAME = "Your apps and location stay the same.";
const NOT_DOWNLOADED = "The diagnostics could not be downloaded. Try again.";

// refused: what is saved can't be used any more, or is missing.
const refused = (state) => badSecret(state.status.code) && !!signWords(state);

// ---------- Cards ----------

function card(name, title, body, kind = "") {
  return `<section class="card setcard${kind}" aria-labelledby="${name}-title" data-region="${name}">` +
    `<h2 class="lbl" id="${name}-title">${title}</h2>${body}</section>`;
}

// cut is a text that may be too long for its line: the title has it whole.
const cut = (tag, attrs, text) => `<${tag}${attrs} title="${esc(text)}">${esc(text)}</${tag}>`;

function accountCard(state, ui) {
  const words = signWords(state), account = state.account || {};
  if (ui.settings.editing && words) return card("account", "Account", (hasLogin(state) ? loginForm : secretForm)(state, ui, words));
  const saved = [], muted = ' class="muted small"';
  let change = ""; // of a kind this window does not know: only the name and "Sign out"
  if (isFile(state)) {
    saved.push(account.fileName || "File saved");
    change = fileButton(state, ui);
  }
  if (words) {
    saved.push(words.saved(account, isBrand(state)));
    change += `<button type="button" class="btn" data-action="update-credentials" data-key="update-credentials"${off(ui)}>${words.update}</button>`;
  }
  return card("account", "Account", `<div class="line">${logo(state.provider, providerName(state), 32)}` +
    `<div class="grow who">${cut("b", "", providerName(state))}${saved.filter(Boolean).map((text) => cut("span", muted, text)).join("")}</div><div class="acts">${change}` +
    `<button type="button" class="btn danger-text" data-action="signout" data-key="signout"${off(ui)}>Sign out</button></div></div>`);
}

// What is typed stays in the field: it is never in ui, nor in this HTML.
// A token or a key.
function secretForm(state, ui, words) {
  const { saving, signError } = ui.settings, kind = signKind(state), { again, help: helpOf } = SECRETS[kind], help = helpOf(state.provider);
  return `<form class="field" data-action="save-credentials" novalidate><label for="new-${kind}">${again}</label>` +
    saveLine(ui, words, secretInput({ id: "new-" + kind, grow: true, describedBy: [signError && kind + "-error", kind + "-help"], invalid: !!signError, checking: saving })) +
    fieldError(kind + "-error", signError) + `<p class="help" id="${kind}-help">${SAME}${help ? " " + help : ""}</p></form>`;
}

// The username is filled in with the saved one, and can be changed: another
// account needs no sign-out, which would remove the kill switch meanwhile.
function loginForm(state, ui, words) {
  const { saving, signError, at } = ui.settings, alone = at === "username";
  const [username, password] = loginInputs({ username: { id: "new-username", value: state.account?.username }, password: { id: "new-password", grow: true },
    error: signError, at, checking: saving, passwordHelp: SAME });
  return '<form class="login" data-action="save-credentials" novalidate>' +
    `<div class="field"><label for="new-username">Username</label>${username}${fieldError("new-username-error", alone ? signError : "")}</div>` +
    `<div class="field"><label for="new-password">Password</label>${saveLine(ui, words, password)}` +
    `${fieldError("new-password-error", alone ? "" : signError)}<p class="help" id="new-password-help">${SAME}</p></div></form>`;
}

// saveLine is the last field with the two buttons of the form.
function saveLine(ui, words, input) {
  const { saving } = ui.settings;
  return `<div class="line">${input}<button type="submit" class="btn primary" data-key="save-credentials"${saving ? " disabled" : off(ui)}>` +
    `${saving ? '<span class="busy spin" aria-hidden="true"></span>Checking…' : "Save"}</button>` +
    `<button type="button" class="btn" data-action="cancel-credentials" data-key="cancel-credentials"${saving ? " disabled" : ""}>Cancel</button></div>` +
    (saving ? `<span class="sr" data-live="polite">${words.checking}</span>` : "");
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
    '<p class="muted small">The report has the version, VPN state, chosen apps, network rules and last log lines. Your sign-in details, keys and home IP address are removed.</p>' +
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

// fieldKey is the field to go to. The username is usually right already.
function fieldKey(ctx) {
  const { signError, at } = ctx.ui.settings;
  if (!hasLogin(ctx.state)) return "new-" + signKind(ctx.state);
  return at === "username" || !signError && !ctx.state.account?.username ? "new-username" : "new-password";
}

// readNew is what to send, or { error, at } when something is missing.
function readNew(state) {
  if (hasLogin(state)) return readLogin(control("new-username").value, control("new-password").value);
  const kind = signKind(state);
  return readSecret(kind, control("new-" + kind).value);
}

function clearSecrets() {
  for (const key of ["new-token", "new-key", "new-password"]) {
    const el = control(key);
    if (el) el.value = "";
  }
}

async function save(ctx) {
  const mine = ctx.ui.settings;
  if (ctx.ui.busy || !signWords(ctx.state)) return;
  const { body, error, at = "" } = readNew(ctx.state);
  if (body) {
    Object.assign(mine, { saving: true, signError: "", at: "" });
    try {
      await ctx.send("signin", { provider: ctx.state.provider, ...body });
      clearSecrets();
      mine.editing = false;
    } catch (e) {
      const wrong = badSecret(e.code), kept = wrong && ctx.state && !refused(ctx.state) && signWords(ctx.state)?.kept;
      Object.assign(mine, { signError: e.message + (kept ? " " + kept : ""), at: wrong ? "both" : "" });
      ctx.refresh(); // without an answer, it may be saved all the same
    }
    mine.saving = false;
  } else {
    Object.assign(mine, { signError: error, at });
  }
  ctx.render();
  if (ctx.state) focusBack(mine.editing ? fieldKey(ctx) : "update-credentials", ["save-credentials", "new-username", "new-password"]);
}

function typing(el, ctx) {
  if (!ctx.ui.settings.signError) return;
  Object.assign(ctx.ui.settings, { signError: "", at: "" });
  ctx.render();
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
  // signError: under the field. at: which one, for a login (see loginInputs).
  init: () => ({ editing: false, saving: false, signError: "", at: "", diagError: "", copied: null }),
  enter(ctx) {
    ctx.ui.settings = settings.init(); // a new object: what still runs belongs to the old one
    ctx.ui.settings.editing = refused(ctx.state); // the banner sends here to update it
    ctx.render();
    if (ctx.ui.settings.editing) focusBack(fieldKey(ctx));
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
      "update-credentials"(el, ctx) {
        ctx.ui.settings.editing = true;
        ctx.render();
        control(fieldKey(ctx)).focus();
      },
      "cancel-credentials"(el, ctx) {
        clearSecrets();
        Object.assign(ctx.ui.settings, { editing: false, signError: "", at: "" });
        ctx.render();
        control("update-credentials").focus();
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
    input: { "new-token": typing, "new-key": typing, "new-username": typing, "new-password": typing },
    change: {
      "replace-file": fileChosen
    },
    submit: { "save-credentials"(el, ctx) { save(ctx); } }
  }
};
