// Sign in: the provider, then its token or file.
import { brand, esc, fieldError, icon } from "./parts.js";

const PROVIDERS = [
  { id: "nordvpn", name: "NordVPN", mono: "N", help: "Nord Account › NordVPN › Set up NordVPN manually › Access token." },
  { id: "wireguard", name: "WireGuard file", mono: "WG", help: "A .conf file from any provider." }
];
const MAX_FILE = 32768;

function providerStep() {
  return '<div class="providers"><h1>Choose your VPN provider</h1><div class="choices">' + PROVIDERS.map((p) =>
    `<button type="button" class="choice" data-action="provider" data-id="${p.id}" data-key="provider-${p.id}">` +
    `<span class="mono" aria-hidden="true">${p.mono}</span><b>${esc(p.name)}</b></button>`).join("") + "</div></div>";
}

function credentialStep(ui) {
  const p = PROVIDERS.find((x) => x.id === ui.signin.provider);
  const field = p.id === "wireguard"
    ? `<div class="field"><div class="drop"><span class="muted">${esc(ui.signin.fileName || "Choose a .conf file")}</span>` +
      '<label class="btn">Choose file<input type="file" class="sr" accept=".conf,text/plain" data-action="file" data-key="file"></label></div></div>'
    : '<div class="field"><label for="token">Access token</label>' +
      `<input class="input" id="token" type="password" autocomplete="off" data-action="token" data-key="token"${ui.busy ? " readonly" : ""}></div>`;
  return '<form class="card signin" data-action="signin" novalidate>' +
    `<div class="head"><button type="button" class="square" data-action="back" data-key="back" aria-label="Back to providers">${icon("back", 16)}</button>` +
    `<span class="mono" aria-hidden="true">${p.mono}</span><h1>${esc(p.name)}</h1></div>` +
    `<p class="muted small">${esc(p.help)}</p><div data-region="field">${field}</div><div data-region="error">${fieldError("signin-error", ui.error)}</div>` +
    `<button type="submit" class="btn primary lg" data-region="submit" data-key="submit"${ui.busy ? " disabled" : ""}>${ui.busy ? "Connecting…" : "Connect"}</button></form>`;
}

function fail(ctx, text) {
  ctx.ui.error = text;
  ctx.render();
}

export const signin = {
  title: "Sign in",
  init: () => ({ provider: "", conf: "", fileName: "" }),
  enter(ctx) { Object.assign(ctx.ui.signin, signin.init()); },
  render(state, ui) {
    const second = !!ui.signin.provider;
    return brand(`<p class="muted">${second ? "Step 2 of 2: sign in" : "Step 1 of 2: provider"}</p>`) +
      `<div class="center">${second ? credentialStep(ui) : providerStep()}</div>`;
  },
  on: {
    click: {
      provider(el, ctx) {
        ctx.ui.error = "";
        Object.assign(ctx.ui.signin, signin.init(), { provider: el.dataset.id });
        ctx.render();
        document.querySelector('[data-key="token"], [data-key="file"]').focus();
      },
      back(el, ctx) {
        ctx.ui.error = "";
        Object.assign(ctx.ui.signin, signin.init());
        ctx.render();
      }
    },
    change: {
      async file(el, ctx) {
        const file = el.files[0];
        if (!file) return;
        if (file.size > MAX_FILE) return fail(ctx, "This file is too large for a WireGuard configuration.");
        ctx.ui.signin.conf = await file.text();
        ctx.ui.signin.fileName = file.name;
        fail(ctx, "");
      }
    },
    submit: {
      signin(form, ctx) {
        const { provider, conf, fileName } = ctx.ui.signin, body = { provider };
        if (provider === "wireguard") {
          if (!conf) return fail(ctx, "Choose a WireGuard file.");
          Object.assign(body, { conf, confName: fileName });
        } else {
          body.token = form.querySelector("#token").value.trim();
          if (!body.token) return fail(ctx, "Paste your access token.");
        }
        ctx.change("signin", body).then((ok) => { if (ok) ctx.go("overview"); });
      }
    }
  }
};
