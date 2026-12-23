// Sign in: the provider, then its token or file.
import { state, ui } from "./core.js";
import { alerts, esc, icon, shield } from "./parts.js";

// Supported now: NordVPN and WireGuard files. The others come later.
export var PROVIDERS = [
  { id: "protonvpn", name: "ProtonVPN", mono: "P" },
  { id: "surfshark", name: "Surfshark", mono: "S" },
  { id: "expressvpn", name: "ExpressVPN", mono: "E" },
  { id: "nordvpn", name: "NordVPN", mono: "N", ready: true,
    help: "Nord Account › NordVPN › Set up NordVPN manually › Access token." },
  { id: "pia", name: "Private Internet Access", mono: "PIA" },
  { id: "ipvanish", name: "IPVanish", mono: "IP" },
  { id: "cyberghost", name: "CyberGhost", mono: "CG" },
  { id: "wireguard", name: "WireGuard file", mono: "WG", ready: true,
    help: "A .conf file from any provider." },
  { id: "openvpn", name: "OpenVPN file", mono: "OV" }
];

export function signIn() {
  var top = '<div class="top brand">' + shield(26, "var(--accent)") + '<span>App VPN</span><div class="grow"></div>' +
    '<span class="muted">' + (ui.step === 1 ? "Step 1 of 2: provider" : "Step 2 of 2: sign in") + "</span></div>";
  return '<div class="main">' + top + alerts() + '<div class="center">' + (ui.step === 1 ? providerStep() : credentialStep()) + "</div></div>";
}
export function providerStep() {
  var tiles = PROVIDERS.map(function (p) {
    return '<button type="button" class="tile" data-action="provider" data-id="' + p.id + '"' + (p.ready ? "" : " disabled") + ">" +
      '<span class="mono" aria-hidden="true">' + esc(p.mono) + "</span><b>" + esc(p.name) + "</b>" +
      (p.ready ? "" : '<span class="soon">Coming soon</span>') + "</button>";
  }).join("");
  var edit = state.canEdit ? "" : '<p class="notice">Open App VPN from the FygoOS desktop, as an admin, to sign in.</p>';
  return '<div class="providers">' + edit + '<h1 style="font-size:28px">Choose your VPN provider</h1><div class="grid3">' + tiles + "</div></div>";
}
export function credentialStep() {
  var p = ui.provider;
  var field = p.id === "wireguard"
    ? '<div class="drop"><span class="muted">' + (ui.fileName ? esc(ui.fileName) : "Choose a .conf file") + "</span>" +
      '<label class="btn">Choose file<input type="file" accept=".conf,text/plain" data-action="file" hidden></label></div>'
    : '<div class="field"><label for="token">Access token</label>' +
      '<input class="input" id="token" type="password" autocomplete="off" placeholder="Paste your access token" value="' + esc(ui.token) + '"></div>';
  return '<form class="card signin" data-form="signin">' +
    '<div class="head"><button type="button" class="square" data-action="back" aria-label="Back to providers">' + icon("back", 16, 2) + "</button>" +
    '<span class="mono" style="width:40px;height:40px;font-size:14px" aria-hidden="true">' + esc(p.mono) + "</span><h1>" + esc(p.name) + "</h1></div>" +
    '<p class="muted small">' + esc(p.help) + "</p>" + field +
    (ui.error ? '<p class="error" role="alert">' + esc(ui.error) + "</p>" : "") +
    '<button type="submit" class="btn primary" style="height:44px"' + (ui.busy ? " disabled" : "") + ">" +
    (ui.busy ? "Connecting…" : "Connect") + "</button></form>";
}
