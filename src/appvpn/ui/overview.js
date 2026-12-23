// Overview: connection, speed, apps and leak test.
import { state, ui } from "./core.js";
import { ago, bytes, esc, header, icon, problem, providerName, readOnly, shield, trying } from "./parts.js";

export function overviewPage() {
  var st = state.status, on = st.state === "connected";
  var place = on ? [st.country, st.city].filter(Boolean).join(", ") || st.server
    : st.state === "connecting" ? "Connecting…" : "Not connected";
  var leak = state.leak;
  var pf = state.provider === "nordvpn" ? "Not available with NordVPN" : "Not available";
  var right = '<span class="muted">' + providerName() + " · WireGuard</span>" +
    '<button type="button" class="btn" data-action="signout" style="min-width:128px"' + (state.canEdit ? "" : " disabled") + ">Disconnect</button>";

  var action = state.provider === "nordvpn" ? '<a class="link" href="#location">Change location</a>'
    : '<button type="button" class="link" data-action="reconnect"' + (state.canEdit ? "" : " disabled") + ">Reconnect</button>";
  var connection = '<section class="card"><div class="row"><div class="lbl">Connection</div>' + action + '</div><div class="place">' + esc(place) + "</div><dl>" +
    "<dt>IP</dt><dd class=\"num\">" + esc(on && st.publicIP ? st.publicIP : "—") + "</dd>" +
    "<dt>Server</dt><dd>" + esc(on ? st.server : st.state === "connecting" ? trying(st) : "—") + "</dd>" +
    "<dt>Connected for</dt><dd>" + (on ? ago(st.since) : "—") + "</dd>" +
    "<dt>Port forwarding</dt><dd>" + pf + "</dd></dl></section>";

  var sp = state.speed, last = sp.length ? sp[sp.length - 1] : [0, 0];
  var speed = '<section class="card"><div class="lbl">Speed</div><div class="speeds">' +
    '<div><div class="legend"><i></i>Download</div><div class="v num">' + bytes(last[0]) + "/s</div></div>" +
    '<div><div class="legend"><i class="up"></i>Upload</div><div class="v num">' + bytes(last[1]) + "/s</div></div></div>" +
    chart(sp) + '<p class="muted small">Last 10 minutes · this session: ' + bytes(state.totalDown) + " down, " + bytes(state.totalUp) + " up</p></section>";

  var apps = state.apps.map(function (a) {
    return "<div><b class=\"grow\">" + esc(a.title) + "</b>" + (a.selected
      ? '<span class="chip ok">' + icon("tick", 12, 2.6) + "Protected</span>"
      : a.recovered ? '<span class="chip bad">Select again</span>'
      : '<span class="chip off">' + icon("dash", 12, 2.6) + (a.docker ? "Docker, not supported" : "Not using VPN") + "</span>") + "</div>";
  }).join("") || '<p class="muted">No app can use the VPN yet.</p>';
  var appsCard = '<section class="card"><div class="row"><div class="lbl">Apps</div><a class="link" href="#apps">Manage apps</a></div>' +
    '<div class="applist">' + apps + "</div></section>";

  var verdict, rows = "";
  var anyApp = state.apps.some(function (a) { return a.selected; });
  if (!leak) {
    verdict = '<div class="verdict muted">' + shield(22, "currentColor") +
      (!anyApp ? "No app uses the VPN" : on ? "Testing…" : "Not tested") + "</div>";
  } else if (leak.error) {
    verdict = '<div class="verdict muted">' + shield(22, "currentColor") + esc(leak.error) + "</div>";
  } else {
    verdict = leak.inconclusive ? '<div class="verdict muted">' + shield(22, "currentColor") + "Not conclusive</div>" +
        (leak.cause ? '<p class="muted small">' + esc(leak.cause) + "</p>" : "")
      : '<div class="verdict" style="color:var(--' + (leak.noLeak ? "ok" : "bad") + ')">' + shield(22, "currentColor") +
        (leak.noLeak ? "No leak found" : leak.dnsLeak && !leak.homeIP ? "DNS leak found" : "Leak found") + "</div>";
    rows = "<dl><dt>IP</dt><dd class=\"num\">" + esc(leak.ip || "None") + "</dd>" +
      "<dt>DNS</dt><dd class=\"num\">" + esc(leak.dnsLeak ? "Home connection" : leak.resolver || (leak.dns ? "Resolver not identified" : "Blocked")) + "</dd>" +
      "<dt>IPv6</dt><dd>" + (leak.ipv6 ? "Open" : "Blocked") + "</dd>" +
      "<dt>Kill switch</dt><dd>" + (state.killSwitch ? "On" : "Off") + "</dd></dl>";
  }
  var leakCard = '<section class="card"><div class="row"><div class="lbl">Leak test</div><span class="small">' +
    (leak ? '<span class="muted">' + ago(leak.at) + " ago · </span>" : "") +
    '<button type="button" class="link" data-action="leaktest"' + (state.canEdit && !ui.busy ? "" : " disabled") + ">" +
    (ui.busy ? "Testing…" : "Run again") + "</button></span></div>" + verdict + rows + "</section>";

  return header("Overview", right) + '<div class="content fit">' + readOnly() + problem() +
    '<div class="grid2">' + connection + speed + appsCard + leakCard + "</div></div>";
}

export function chart(sp) {
  var w = 320, h = 96, max = 1;
  sp.forEach(function (s) { max = Math.max(max, s[0], s[1]); });
  function path(k) {
    if (sp.length < 2) return "M0 " + (h - 1) + "L" + w + " " + (h - 1);
    return sp.map(function (s, i) {
      return (i ? "L" : "M") + (i * w / (sp.length - 1)).toFixed(1) + " " + (h - 2 - s[k] / max * (h - 8)).toFixed(1);
    }).join("");
  }
  var down = path(0);
  return '<svg class="chart" viewBox="0 0 ' + w + " " + h + '" preserveAspectRatio="none" role="img" aria-label="Speed over the last 10 minutes">' +
    '<path d="M0 24H320M0 60H320" stroke="var(--line)" vector-effect="non-scaling-stroke"></path>' +
    '<path d="' + down + "L" + w + " " + h + "L0 " + h + 'Z" fill="var(--accent-soft)"></path>' +
    '<path d="' + down + '" fill="none" stroke="var(--accent)" stroke-width="2" vector-effect="non-scaling-stroke"></path>' +
    '<path d="' + path(1) + '" fill="none" stroke="var(--up)" stroke-width="2" vector-effect="non-scaling-stroke"></path></svg>';
}
