// Sign in: the provider, then its token, its private key, its username and
// password, or a file, with a username and password or not.
//
// What is typed is only in its field, and the content of the file is read for
// the request alone: neither is ever in ui nor in the HTML.
import { readFile } from "./dialog.js";
import {
  FILES, SECRETS, badSecret, brand, esc, fieldError, fileHelp, icon, isPlainFile, loginInputs, logo, notice, readLogin, readSecret, retryButton, secretInput, usernameHelp
} from "./parts.js";
import { focusLater } from "./render.js";

// FORMS is step 2, by what the provider asks for (sign). The providers are in
// the state. typed: the fields to clear. focus: the field to go to. read: what
// to send, or { error, at } when something is missing.
const FORMS = {
  token: secretForm("token"),
  key: secretForm("key"),
  login: {
    step: "sign in", fields: loginFields, submit: "Sign in", typed: ["username", "password"],
    focus: (my) => my.at === "username" || !my.error && !my.notice ? "username" : "password",
    read: () => readLogin(control("username").value, control("password").value)
  },
  file: {
    step: "file", fields: fileField, submit: "Use this file", typed: [], focus: () => "file",
    read: (my) => my.file ? { body: {} } : { error: FILES.file.empty, at: "file" }
  },
  file_login: {
    step: "file", submit: "Use this file", typed: ["username", "password"],
    fields: (my) => fileField(about(my, true)) + loginFields(about(my, false)),
    focus: (my) => my.at === "file" || !my.error && !my.notice ? "file" : my.at === "username" || !control("username").value ? "username" : "password",
    read(my) {
      if (!my.file) return { error: FILES.file_login.empty, at: "file" };
      const username = control("username").value, password = control("password").value;
      return isPlainFile(my.provider.id) && !username.trim() && !password ? { body: {} } : readLogin(username, password);
    }
  }
};

// about keeps the error for the file, or for the other fields of the same form.
const about = (my, file) => (my.at === "file") === file ? my : { ...my, error: "", at: "" };

// secretForm is the form of one secret field, a token or a key.
function secretForm(kind) {
  return {
    step: "sign in", fields: (my) => secretField(kind, my), submit: "Sign in", typed: [kind], focus: () => kind,
    read: () => readSecret(kind, control(kind).value)
  };
}

// usable: one that asks for something this window has no form for is shown as
// the ones to come.
const usable = (p) => !p.soon && Object.hasOwn(FORMS, p.sign);

// Errors about what was typed or the file itself: shown under the field. The
// others are not its fault: a notice, and "Try again".
const FILE_ERRORS = ["invalid_file", "file_too_large", "file_no_endpoint", "file_many_peers"];
// fieldOf is what an error is about (at), "" for the others.
const fieldOf = (code) => FILE_ERRORS.includes(code) ? "file" : badSecret(code) || code === "login_needed" ? "both" : "";

// tile: only a usable provider is a control. role="list" is for Safari, which
// drops the list with its bullets.
function tile(p) {
  const face = `${logo(p.id, p.name, 40)}<b>${esc(p.name)}</b>`;
  return usable(p)
    ? `<li><button type="button" class="choice" data-action="provider" data-id="${esc(p.id)}" data-key="provider-${esc(p.id)}">${face}</button></li>`
    : `<li><div class="choice soon">${face}<span class="sr">, not available yet</span><span class="when" aria-hidden="true">Soon</span></div></li>`;
}

// choices is empty when the server has another version than this window.
const choices = (state) => Array.isArray(state.providers) ? state.providers : [];

function providerStep(state, ui) {
  const tiles = choices(state).map(tile).join("");
  return '<div class="providers"><h1 id="providers-title">Choose your VPN provider</h1>' +
    (tiles ? `<ul class="choices" role="list" aria-labelledby="providers-title">${tiles}</ul></div>`
      // The notice of a server that does not answer has the button already.
      : notice("App VPN did not understand this request. Reload the window, then try again.", { action: ui.stale ? "" : retryButton }) + "</div>");
}

// field is a control with its error and its help, if any, under it.
function field(id, html, error, help) {
  return `<div class="field">${html}<div class="alerts in" data-region="${id}-error">${fieldError(id + "-error", error)}</div>` +
    `${help ? `<p class="help" id="${id}-help">${help}</p>` : ""}</div>`;
}

// The input is a region: an error changes its attributes, not what is typed.
const region = (id) => ({ id, more: ` data-region="${id}"` });

function secretField(kind, my) {
  const { label, help: helpOf } = SECRETS[kind], help = helpOf(my.provider.id);
  return field(kind, `<label for="${kind}">${label}</label>` +
    secretInput({ ...region(kind), describedBy: [my.error && kind + "-error", help && kind + "-help"], invalid: !!my.error, checking: !!my.checking }), my.error, help);
}

function loginFields(my) {
  const { id, name, sign } = my.provider, { error, at } = my, alone = at === "username", help = usernameHelp(id);
  const optional = sign === "file_login" && isPlainFile(id) ? " (optional)" : "";
  // With a file, the username and password are not those of the account.
  const passwordHelp = "App VPN saves it on your NAS, to connect again by itself." + (sign === "login" ? ` It also opens your ${esc(name)} account.` : "");
  const [username, password] = loginInputs({ username: region("username"), password: region("password"),
    error, at, checking: !!my.checking, usernameHelp: help, passwordHelp });
  return field("username", `<label for="username">Username${optional}</label>` + username, alone ? error : "", help) +
    field("password", `<label for="password">Password${optional}</label>` + password, alone ? "" : error, passwordHelp);
}

function fileField(my) {
  const over = my.over && !my.checking, help = fileHelp(my.provider.id), { accept, type } = FILES[my.provider.sign];
  const input = `<input type="file" class="sr" id="file" accept="${accept}" data-action="file" data-key="file" aria-describedby="${my.error ? "file-error " : ""}file-help"${my.error ? ' aria-invalid="true"' : ""}${my.checking ? " disabled" : ""}>`;
  let inside;
  if (over) inside = icon("file", 24) + "<b>Drop the file to add it</b>";
  else if (my.file) inside = `${icon("file", 20)}<b class="grow">${esc(my.file.name)}</b>${my.checking ? "" : '<span class="btn">Replace file</span>'}`;
  else inside = `<span class="muted">Drop a ${type} file here</span><span class="btn">Choose file</span>`;
  return field("file", `<label class="drop${over ? " over" : my.file ? " chosen" : ""}" data-action="drop" data-region="drop">${input}${inside}</label>`, my.error, help);
}

function credentialStep(my) {
  const { id, name, sign } = my.provider, form = FORMS[sign];
  return '<form class="card signin" data-action="signin" novalidate>' +
    `<div class="head"><button type="button" class="square" data-action="back" data-key="back" aria-label="Back to providers">${icon("back", 16)}</button>` +
    `${logo(id, name, 32)}<h1>${esc(name)}</h1></div>` +
    form.fields(my) +
    `<div class="alerts in" data-region="notice">${my.notice ? notice(my.notice) : ""}</div>` +
    `<button type="submit" class="btn primary lg" data-region="submit" data-key="submit"${my.checking ? " disabled" : ""}>` +
    `${my.checking ? '<span class="busy spin" aria-hidden="true"></span><span data-live="polite">Checking…</span>' : my.notice ? "Try again" : form.submit}</button></form>`;
}

const control = (key) => document.querySelector(`#app [data-key="${key}"]`);

// focus also works while the user is in another window of FygoOS: it waits.
function focus(ctx, key) {
  if (document.hasFocus()) return control(key)?.focus();
  focusLater(key);
  ctx.render();
}

// fail shows an error, and goes back to the field.
function fail(ctx, change) {
  const my = Object.assign(ctx.ui.signin, { checking: null, error: "", at: "", notice: "" }, change);
  ctx.render();
  focus(ctx, FORMS[my.provider.sign].focus(my));
}

function choose(ctx, files) {
  const my = ctx.ui.signin;
  if (my.checking || !files.length) return;
  if (files.length > 1) return fail(ctx, { file: null, error: "You dropped several files. Drop only one.", at: "file" });
  const { max, large } = FILES[my.provider.sign], tooLarge = files[0].size > max;
  Object.assign(my, { file: files[0], notice: "", error: tooLarge ? large : "", at: tooLarge ? "file" : "" });
  ctx.render();
}

// send signs in. Back aborts it: the server then saves nothing, unless it had
// already, and the next state tells.
async function send(ctx) {
  const my = ctx.ui.signin, { provider: { id, sign }, file } = my;
  const { body: typed, ...missing } = FORMS[sign].read(my);
  if (!typed) return fail(ctx, missing);
  const abort = new AbortController();
  Object.assign(my, { checking: abort, error: "", at: "", notice: "", over: false });
  ctx.render();

  const body = { provider: id, ...typed };
  if (file) {
    try {
      Object.assign(body, await readFile(file, sign));
    } catch (e) {
      if (my.checking === abort) fail(ctx, { error: e.message, at: "file" });
      return;
    }
    if (my.checking !== abort) return;
  }
  try {
    await ctx.request("signin", body, { abort });
  } catch (e) {
    if (my.checking === abort) {
      const at = fieldOf(e.code);
      fail(ctx, at ? { error: e.message, at } : { notice: e.message });
    }
    ctx.refresh(); // it may be saved all the same
    return;
  }
  if (my.checking !== abort) return ctx.refresh();
  clearFields(sign);
  await ctx.refresh();
  if (ctx.state?.signedIn) Object.assign(my, signin.init());
  ctx.go("overview");
}

function clearFields(sign) {
  for (const key of FORMS[sign].typed) {
    const el = control(key);
    if (el) el.value = "";
  }
}

// typing: what was wrong may be right now, but not the file.
function typing(el, ctx) {
  const my = ctx.ui.signin;
  if (my.at === "file" || !my.error && !my.notice) return;
  my.error = my.at = my.notice = "";
  ctx.render();
}

export const signin = {
  title: "Sign in",
  // provider: the one chosen, an entry of state.providers, null in step 1. It is
  // kept: the state no longer has them once signed in, even from another window.
  // file: the File chosen, not its content. error: under the field. at: which one,
  // "file" or as in loginInputs. notice: above the button. checking: the
  // AbortController of the request in progress.
  init: () => ({ provider: null, file: null, over: false, error: "", at: "", notice: "", checking: null }),
  // Signed out again, maybe from another window: what was in progress is over.
  enter(ctx) {
    Object.assign(ctx.ui.signin, signin.init());
    ctx.render();
  },
  render(state, ui) {
    const my = ui.signin, p = my.provider;
    return brand(`<p class="muted">${p ? "Step 2 of 2: " + FORMS[p.sign].step : "Step 1 of 2: provider"}</p>`) +
      `<div class="center">${p ? credentialStep(my) : providerStep(state, ui)}</div>`;
  },
  on: {
    click: {
      provider(el, ctx) {
        const provider = choices(ctx.state).find((p) => p.id === el.dataset.id && usable(p));
        if (!provider) return;
        Object.assign(ctx.ui.signin, signin.init(), { provider });
        ctx.render();
        focus(ctx, FORMS[provider.sign].focus(ctx.ui.signin));
      },
      back(el, ctx) {
        const { provider, checking } = ctx.ui.signin;
        if (provider) clearFields(provider.sign);
        Object.assign(ctx.ui.signin, signin.init());
        checking?.abort();
        ctx.render();
        if (provider) focus(ctx, "provider-" + provider.id);
      }
    },
    input: { token: typing, key: typing, username: typing, password: typing },
    change: {
      file(el, ctx) {
        const files = [...el.files];
        el.value = ""; // so that the same file can be chosen again, once corrected
        choose(ctx, files);
      }
    },
    dragover: {
      drop(el, ctx, event) { setOver(ctx, event.dataTransfer.types.includes("Files")); }
    },
    dragleave: {
      drop(el, ctx, event) { if (!el.contains(event.relatedTarget)) setOver(ctx, false); }
    },
    drop: {
      drop(el, ctx, event) {
        const files = [...event.dataTransfer.files];
        setOver(ctx, false);
        choose(ctx, files);
      }
    },
    submit: {
      signin(form, ctx) { if (ctx.ui.signin.provider && !ctx.ui.signin.checking) return send(ctx); }
    }
  }
};

function setOver(ctx, over) {
  const my = ctx.ui.signin;
  if (my.over === over || my.checking) return;
  my.over = over;
  ctx.render();
}
