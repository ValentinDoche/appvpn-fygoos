// Overview: connection, speed, apps and leak test.
import { NONE, agoTime, appChip, bytes, changeError, countdown, esc, header, icon, isFile, notice, place, since } from "./parts.js";

// trying says what a connection in progress is doing.
function trying(st) {
  if (!st.attempt) return "Waiting for " + st.server; // the connection was repaired
  return (st.server ? "Trying " + st.server : "Looking for a server") + ", attempt " + st.attempt;
}

function connection(state, ui) {
  const st = state.status, on = st.state === "connected";
  const title = on ? place(st) || st.server : st.state === "connecting" ? "Connecting…" : "Not connected";
  const action = isFile(state)
    ? `<button type="button" class="link" data-action="reconnect" data-key="reconnect"${ui.busy ? " disabled" : ""}>Reconnect</button>`
    : '<a class="link" href="#location" data-key="change-location">Change location</a>';
  return `<div class="row"><h2 class="lbl">Connection</h2>${action}</div><p class="place">${esc(title)}</p><dl>` +
    `<dt>VPN IP address</dt><dd class="num">${on && st.publicIP ? esc(st.publicIP) : NONE}</dd>` +
    `<dt>Server</dt><dd>${on ? esc(st.server) : st.state === "connecting" ? esc(trying(st)) : NONE}</dd>` +
    `<dt>Connected for</dt><dd>${on ? since(st.since) : NONE}</dd></dl>`;
}

function speed(state) {
  const [down, up] = state.speed.at(-1) || [0, 0];
  return '<h2 class="lbl">Speed</h2><div class="speeds">' +
    `<div><div class="legend"><i></i>Download</div><div class="v num">${bytes(down)}/s</div></div>` +
    `<div><div class="legend"><i class="up"></i>Upload</div><div class="v num">${bytes(up)}/s</div></div></div>` +
    chart(state.speed) + `<p class="muted small">Last 10 minutes. This connection: ${bytes(state.totalDown)} down, ${bytes(state.totalUp)} up.</p>`;
}

function chart(samples) {
  const w = 320, h = 96, max = Math.max(1, ...samples.flat());
  const path = (k) => samples.length < 2 ? `M0 ${h - 1}L${w} ${h - 1}` : samples.map((s, i) =>
    (i ? "L" : "M") + (i * w / (samples.length - 1)).toFixed(1) + " " + (h - 2 - s[k] / max * (h - 8)).toFixed(1)).join("");
  const down = path(0);
  return `<svg class="chart" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" role="img" aria-label="Speed over the last 10 minutes">` +
    `<path class="gl" d="M0 24H320M0 60H320"></path><path class="area" d="${down}L${w} ${h}L0 ${h}Z"></path>` +
    `<path class="down" d="${down}"></path><path class="upl" d="${path(1)}"></path></svg>`;
}

function appsCard(state, ui) {
  return '<div class="row"><h2 class="lbl">Apps</h2><a class="link" href="#apps" data-key="manage-apps">Manage apps</a></div><div class="applist" data-scroll="apps">' +
    (state.apps.map((a) => `<div><b class="grow">${esc(a.title)}</b>${appChip(a, ui)}</div>`).join("") || '<p class="muted">No app can use the VPN yet.</p>') + "</div>";
}

function leakCard(state, ui) {
  const leak = state.leak, testing = ui.testing || state.leakRunning;
  const verdict = (tone, iconName, text) => `<p class="verdict ${tone}">${icon(iconName, 20)}${esc(text)}</p>`;
  let html = `<div class="row"><h2 class="lbl">Leak test</h2><div class="grow"></div>${leak ? `<span class="muted small">${agoTime(leak.at)}</span>` : ""}` +
    `<button type="button" class="link" data-action="leaktest" data-key="leaktest"${testing || ui.busy || ui.stale ? " disabled" : ""}>${testing ? "Testing…" : "Run again"}</button></div>`;
  if (!leak) return html + verdict("muted", "dash", testing ? "Testing…" : "Not tested yet");
  if (leak.error) return html + verdict("muted", "dash", leak.error);
  if (leak.blocked) html += verdict("muted", "lock", "Blocked");
  else if (leak.inconclusive) html += verdict("muted", "question", "Test not conclusive") + (leak.cause ? `<p class="muted small">${esc(leak.cause)}</p>` : "");
  else if (leak.noLeak) html += verdict("ok", "tick", "No leak found");
  else html += verdict("bad", "warning", leak.dnsLeak && !leak.homeIP ? "DNS leak found" : "Leak found");
  return html + `<dl><dt>IP</dt><dd class="num">${esc(leak.ip || "None")}</dd>` +
    `<dt>DNS</dt><dd class="num">${esc(leak.dnsLeak ? "Home connection" : leak.resolver || (leak.dns ? "Not confirmed" : "No answer"))}</dd>` +
    `<dt>IPv6</dt><dd>${leak.ipv6 ? "Open" : "Blocked"}</dd><dt>Kill switch</dt><dd>${state.killSwitch ? "On" : "Off"}</dd></dl>`;
}

export const overview = {
  title: "Overview",
  init: () => ({}),
  render(state, ui) {
    const st = state.status, stale = ui.stale ? " stale" : "";
    const problem = st.state === "error" ? notice(st.error, { more: st.retryAt ? countdown(st.retryAt) : "" }) : "";
    const card = (name, html) => `<section class="card" data-region="${name}">${html}</section>`;
    return header("Overview", `<span class="muted">${isFile(state) ? "WireGuard file" : "NordVPN · WireGuard"}</span>` +
      `<button type="button" class="btn" data-region="signout" data-action="signout" data-key="signout"${ui.busy ? " disabled" : ""}>Disconnect</button>`) +
      `<div class="content fit"><div class="alerts in" data-region="problem">${problem}${changeError(ui)}</div><div class="grid2${stale}">` +
      card("connection", connection(state, ui)) + card("speed", speed(state)) + card("apps", appsCard(state, ui)) + card("leak", leakCard(state, ui)) + "</div></div>";
  },
  on: {
    click: {
      signout(el, ctx) { ctx.change("signout"); },
      reconnect(el, ctx) { ctx.change("reconnect"); },
      leaktest(el, ctx) { ctx.change("leaktest"); }
    }
  }
};
