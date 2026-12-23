// Sign in: the provider, then its token or file.
//
// The token is only in its field, and the content of the file is read for the
// request alone: neither is ever in ui nor in the HTML.
import { FILE_TOO_LARGE, MAX_FILE, readFile } from "./dialog.js";
import { brand, esc, fieldError, icon, logo, notice, retryButton, tokenHelp } from "./parts.js";
import { focusLater } from "./render.js";

// FORMS is step 2, by what the provider asks for (sign). The providers are in
// the state.
const FORMS = {
  token: { step: "sign in", field: tokenField, key: "token", submit: "Sign in", empty: "Paste your access token." },
  file: { step: "file", field: fileField, key: "file", submit: "Use this file", empty: "Choose a WireGuard file." }
};

// usable: one that asks for something this window has no form for is shown as
// the ones to come.
const usable = (p) => !p.soon && Object.hasOwn(FORMS, p.sign);

// Errors about the token or the file itself: shown under the field. The others
// are not its fault: a notice, and "Try again".
const FIELD_ERRORS = ["bad_credentials", "invalid_file", "file_too_large", "file_no_endpoint", "file_many_peers"];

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

// describe links a field to its help, if any, and its error.
function describe(id, my, help) {
  const ids = [my.error && id + "-error", help && id + "-help"].filter(Boolean).join(" ");
  return (ids ? `aria-describedby="${ids}"` : "") + (my.error ? ' aria-invalid="true"' : "");
}

function under(id, my, help) {
  return `<div class="alerts in" data-region="error">${fieldError(id + "-error", my.error)}</div>${help ? `<p class="help" id="${id}-help">${help}</p>` : ""}`;
}

// The input is a region: an error changes its attributes, not what is typed.
function tokenField(my) {
  const help = tokenHelp(my.provider.id);
  return '<label for="token">Access token</label>' +
    '<input class="input" id="token" type="password" autocomplete="off" spellcheck="false" data-action="token" data-key="token" data-region="token" ' +
    `${describe("token", my, help)}${my.checking ? " readonly" : ""}>` +
    under("token", my, help);
}

function fileField(my) {
  const over = my.over && !my.checking, help = "Your VPN provider gives you this file. It stays on your NAS.";
  const input = `<input type="file" class="sr" id="file" accept=".conf,text/plain" data-action="file" data-key="file" ${describe("file", my, help)}${my.checking ? " disabled" : ""}>`;
  let inside;
  if (over) inside = icon("file", 24) + "<b>Drop the file to add it</b>";
  else if (my.file) inside = `${icon("file", 20)}<b class="grow">${esc(my.file.name)}</b>${my.checking ? "" : '<span class="btn">Replace file</span>'}`;
  else inside = '<span class="muted">Drop a .conf file here</span><span class="btn">Choose file</span>';
  return `<label class="drop${over ? " over" : my.file ? " chosen" : ""}" data-action="drop" data-region="drop">${input}${inside}</label>` +
    under("file", my, help);
}

function credentialStep(my) {
  const { id, name, sign } = my.provider, form = FORMS[sign];
  return '<form class="card signin" data-action="signin" novalidate>' +
    `<div class="head"><button type="button" class="square" data-action="back" data-key="back" aria-label="Back to providers">${icon("back", 16)}</button>` +
    `${logo(id, name, 32)}<h1>${esc(name)}</h1></div>` +
    `<div class="field">${form.field(my)}</div>` +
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
  const my = Object.assign(ctx.ui.signin, { checking: null, error: "", notice: "" }, change);
  ctx.render();
  focus(ctx, FORMS[my.provider.sign].key);
}

function choose(ctx, files) {
  const my = ctx.ui.signin;
  if (my.checking || !files.length) return;
  if (files.length > 1) return fail(ctx, { file: null, error: "You dropped several files. Drop only one." });
  Object.assign(my, { file: files[0], notice: "", error: files[0].size > MAX_FILE ? FILE_TOO_LARGE : "" });
  ctx.render();
}

// send signs in. Back aborts it: the server then saves nothing, unless it had
// already, and the next state tells.
async function send(ctx) {
  const my = ctx.ui.signin, { provider: { id, sign }, file } = my;
  const token = sign === "token" ? control("token").value.trim() : "";
  if (!token && !file) return fail(ctx, { error: FORMS[sign].empty });
  const abort = new AbortController();
  Object.assign(my, { checking: abort, error: "", notice: "", over: false });
  ctx.render();

  const body = { provider: id };
  if (file) {
    try {
      Object.assign(body, { conf: await readFile(file), confName: file.name });
    } catch (e) {
      if (my.checking === abort) fail(ctx, { error: e.message });
      return;
    }
    if (my.checking !== abort) return;
  } else {
    body.token = token;
  }
  try {
    await ctx.request("signin", body, { abort });
  } catch (e) {
    if (my.checking === abort) {
      fail(ctx, FIELD_ERRORS.includes(e.code) ? { error: e.message } : { notice: e.message });
    }
    ctx.refresh(); // it may be saved all the same
    return;
  }
  if (my.checking !== abort) return ctx.refresh();
  clearToken();
  await ctx.refresh();
  if (ctx.state?.signedIn) Object.assign(my, signin.init());
  ctx.go("overview");
}

function clearToken() {
  const field = control("token");
  if (field) field.value = "";
}

export const signin = {
  title: "Sign in",
  // provider: the one chosen, an entry of state.providers, null in step 1. It is
  // kept: the state no longer has them once signed in, even from another window.
  // file: the File chosen, not its content. error: under the field. notice: above
  // the button. checking: the AbortController of the request in progress.
  init: () => ({ provider: null, file: null, over: false, error: "", notice: "", checking: null }),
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
        focus(ctx, FORMS[provider.sign].key);
      },
      back(el, ctx) {
        const { provider, checking } = ctx.ui.signin;
        clearToken();
        Object.assign(ctx.ui.signin, signin.init());
        checking?.abort();
        ctx.render();
        if (provider) focus(ctx, "provider-" + provider.id);
      }
    },
    input: {
      token(el, ctx) {
        const my = ctx.ui.signin;
        if (!my.error && !my.notice) return;
        my.error = my.notice = "";
        ctx.render();
      }
    },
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
