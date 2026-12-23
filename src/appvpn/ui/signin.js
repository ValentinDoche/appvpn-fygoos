// Sign in: the provider, then its token or file.
//
// The token is only in its field, and the content of the file is read for the
// request alone: neither is ever in ui nor in the HTML.
import { FILE_TOO_LARGE, MAX_FILE, readFile } from "./dialog.js";
import { brand, esc, fieldError, icon, notice } from "./parts.js";
import { focusLater } from "./render.js";

const PROVIDERS = {
  nordvpn: {
    name: "NordVPN", mono: "N", about: "Sign in with an access token from your Nord Account.",
    step: "sign in", field: tokenField, key: "token", submit: "Sign in", empty: "Paste your access token."
  },
  wireguard: {
    name: "WireGuard file", mono: "WG", about: "Works with any provider that gives you a WireGuard .conf file.",
    step: "file", field: fileField, key: "file", submit: "Use this file", empty: "Choose a WireGuard file."
  }
};

// Errors about the token or the file itself: shown under the field. The others
// are not its fault: a notice, and "Try again".
const FIELD_ERRORS = ["bad_credentials", "invalid_file", "file_too_large", "file_no_endpoint", "file_many_peers"];
// invalid_file has several causes: only the server has the right sentence.
const SENTENCES = {
  file_too_large: FILE_TOO_LARGE,
  file_no_endpoint: "This file has no server address. Download it again from your provider.",
  file_many_peers: "This file has more than one server. Use a file with one server."
};

function providerStep() {
  return '<div class="providers"><h1>Choose your VPN provider</h1><div class="choices">' + Object.entries(PROVIDERS).map(([id, p]) =>
    `<button type="button" class="choice" data-action="provider" data-id="${id}" data-key="provider-${id}">` +
    `<span class="mono" aria-hidden="true">${p.mono}</span><b>${p.name}</b><span class="muted">${p.about}</span></button>`).join("") + "</div></div>";
}

// describe links a field to its help and its error.
function describe(id, my) {
  return `aria-describedby="${my.error ? id + "-error " : ""}${id}-help"${my.error ? ' aria-invalid="true"' : ""}`;
}

function under(id, my, help) {
  return `<div class="alerts in" data-region="error">${fieldError(id + "-error", my.error)}</div><p class="help" id="${id}-help">${help}</p>`;
}

// The input is a region: an error changes its attributes, not what is typed.
function tokenField(my) {
  return '<label for="token">Access token</label>' +
    '<input class="input" id="token" type="password" autocomplete="off" spellcheck="false" data-action="token" data-key="token" data-region="token" ' +
    `${describe("token", my)}${my.checking ? " readonly" : ""}>` +
    under("token", my, "Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token.");
}

function fileField(my) {
  const over = my.over && !my.checking;
  const input = `<input type="file" class="sr" id="file" accept=".conf,text/plain" data-action="file" data-key="file" ${describe("file", my)}${my.checking ? " disabled" : ""}>`;
  let inside;
  if (over) inside = icon("file", 24) + "<b>Drop the file to add it</b>";
  else if (my.file) inside = `${icon("file", 20)}<b class="grow">${esc(my.file.name)}</b>${my.checking ? "" : '<span class="btn">Replace file</span>'}`;
  else inside = '<span class="muted">Drop a .conf file here</span><span class="btn">Choose file</span>';
  return `<label class="drop${over ? " over" : my.file ? " chosen" : ""}" data-action="drop" data-region="drop">${input}${inside}</label>` +
    under("file", my, "Your VPN provider gives you this file. It stays on your NAS.");
}

function credentialStep(my) {
  const p = PROVIDERS[my.provider];
  return '<form class="card signin" data-action="signin" novalidate>' +
    `<div class="head"><button type="button" class="square" data-action="back" data-key="back" aria-label="Back to providers">${icon("back", 16)}</button>` +
    `<span class="mono" aria-hidden="true">${p.mono}</span><h1>${p.name}</h1></div>` +
    `<div class="field">${p.field(my)}</div>` +
    `<div class="alerts in" data-region="notice">${my.notice ? notice(my.notice) : ""}</div>` +
    `<button type="submit" class="btn primary lg" data-region="submit" data-key="submit"${my.checking ? " disabled" : ""}>` +
    `${my.checking ? '<span class="busy spin" aria-hidden="true"></span><span data-live="polite">Checking…</span>' : my.notice ? "Try again" : p.submit}</button></form>`;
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
  focus(ctx, PROVIDERS[my.provider].key);
}

function choose(ctx, files) {
  const my = ctx.ui.signin;
  if (my.checking || !files.length) return;
  if (files.length > 1) return fail(ctx, { file: null, error: PROVIDERS.wireguard.empty });
  Object.assign(my, { file: files[0], notice: "", error: files[0].size > MAX_FILE ? FILE_TOO_LARGE : "" });
  ctx.render();
}

// send signs in. Back aborts it: the server then saves nothing, unless it had
// already, and the next state tells.
async function send(ctx) {
  const my = ctx.ui.signin, { provider, file } = my, p = PROVIDERS[provider];
  const token = provider === "nordvpn" ? control("token").value.trim() : "";
  if (!token && !file) return fail(ctx, { error: p.empty });
  const abort = new AbortController();
  Object.assign(my, { checking: abort, error: "", notice: "", over: false });
  ctx.render();

  const body = { provider };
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
      const text = SENTENCES[e.code] || e.message;
      fail(ctx, FIELD_ERRORS.includes(e.code) ? { error: text } : { notice: text });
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
  // file: the File chosen, not its content. error: under the field. notice: above
  // the button. checking: the AbortController of the request in progress.
  init: () => ({ provider: "", file: null, over: false, error: "", notice: "", checking: null }),
  enter(ctx) { Object.assign(ctx.ui.signin, signin.init()); },
  render(state, ui) {
    const my = ui.signin, p = PROVIDERS[my.provider];
    return brand(`<p class="muted">${p ? "Step 2 of 2: " + p.step : "Step 1 of 2: provider"}</p>`) +
      `<div class="center">${p ? credentialStep(my) : providerStep()}</div>`;
  },
  on: {
    click: {
      provider(el, ctx) {
        const provider = el.dataset.id;
        Object.assign(ctx.ui.signin, signin.init(), { provider });
        ctx.render();
        focus(ctx, PROVIDERS[provider].key);
      },
      back(el, ctx) {
        const { provider, checking } = ctx.ui.signin;
        clearToken();
        Object.assign(ctx.ui.signin, signin.init());
        checking?.abort();
        ctx.render();
        focus(ctx, "provider-" + provider);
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
      signin(form, ctx) { if (!ctx.ui.signin.checking) return send(ctx); }
    }
  }
};

function setOver(ctx, over) {
  const my = ctx.ui.signin;
  if (my.over === over || my.checking) return;
  my.over = over;
  ctx.render();
}
