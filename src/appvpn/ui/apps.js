// Apps that use the VPN, and the options.
import { NONE, appChip, changeError, esc, header } from "./parts.js";

function row(app, state, ui) {
  const ip = app.selected && !app.docker && state.status.state === "connected" && state.status.publicIP;
  return `<tr><th scope="row">${esc(app.title)}</th><td>${appChip(app, ui)}</td><td class="num">${ip ? esc(ip) : NONE}</td>` +
    `<td class="r"><button type="button" class="switch" role="switch" aria-checked="${app.selected}" aria-label="${esc(app.title)} uses the VPN" ` +
    `data-action="app" data-name="${esc(app.name)}" data-key="app-${esc(app.name)}"${ui.busy || app.docker && !app.selected ? " disabled" : ""}></button></td></tr>`;
}

function option(ui, key, title, text, on, locked = false) {
  return `<div class="setting"><div class="grow"><b>${title}</b><span class="muted">${text}</span></div>` +
    `<button type="button" class="switch" role="switch" aria-checked="${on}" aria-label="${title}" data-action="option" data-option="${key}" data-key="${key}"${ui.busy || locked ? " disabled" : ""}></button></div>`;
}

async function download(ctx) {
  try {
    const url = URL.createObjectURL(await ctx.request("diagnostics", {}, { read: "blob" }));
    Object.assign(document.createElement("a"), { href: url, download: "appvpn-diagnostics.txt" }).click();
    setTimeout(() => URL.revokeObjectURL(url), 10000);
  } catch {
    ctx.ui.error = "The diagnostics could not be downloaded.";
    ctx.render();
  }
}

export const apps = {
  title: "Apps",
  init: () => ({}),
  render(state, ui) {
    const used = state.apps.filter((a) => a.selected).length;
    return header("Apps", `<span class="muted" data-region="used">${used} of ${state.apps.length} apps use the VPN</span>`) +
      `<div class="content fit stack"><div class="alerts in" data-region="problem">${changeError(ui)}</div>` +
      (state.apps.length ? '<section class="card table" data-scroll="apps" tabindex="0" aria-label="Apps"><table><thead><tr><th scope="col" class="c-app">App</th><th scope="col" class="c-status">Status</th>' +
        '<th scope="col" class="c-ip">VPN IP address</th><th scope="col" class="c-use r">Use VPN</th></tr></thead>' +
        `<tbody data-region="apps">${state.apps.map((a) => row(a, state, ui)).join("")}</tbody></table></section>`
        : '<p class="muted">No app can use the VPN: only apps that run as their own user are listed.</p>') +
      '<section class="card setcard" data-region="options">' +
      option(ui, "killSwitch", "Kill switch", "Cuts these apps off the internet if the VPN drops.", state.killSwitch) +
      option(ui, "blockIPv6", "Block IPv6", state.killSwitch ? "Always on while the kill switch is on." : "Stops these apps from using IPv6 outside the VPN.", state.ipv6Blocked, state.killSwitch) +
      '<div class="setting"><div class="grow"><b>Diagnostics</b><span class="muted">A text file for a bug report. It lists the chosen apps and hides your keys and public addresses.</span></div>' +
      '<button type="button" class="btn" data-action="diagnostics" data-key="diagnostics">Download diagnostics</button></div></section></div>';
  },
  on: {
    click: {
      app(el, ctx) { ctx.change("apps", { name: el.dataset.name, on: el.getAttribute("aria-checked") !== "true" }); },
      option(el, ctx) { ctx.change("options", { [el.dataset.option]: el.getAttribute("aria-checked") !== "true" }); },
      diagnostics(el, ctx) { ctx.ui.error = ""; ctx.render(); download(ctx); }
    }
  }
};
