// Apps that use the VPN, and the options.
import { state } from "./core.js";
import { esc, header, problem, readOnly } from "./parts.js";

export function appsPage() {
  var used = state.apps.filter(function (a) { return a.selected; }).length;
  var leakIP = state.status.state === "connected" && state.status.publicIP;
  var rows = state.apps.map(function (a) {
    var chip = a.selected ? '<span class="chip ok">Protected</span>'
      : a.recovered ? '<span class="chip bad" title="Still protected, but your selection was lost.">Select again</span>'
      : a.docker ? '<span class="chip off" title="Its traffic goes through Docker, not through its user.">Docker, not supported</span>'
      : '<span class="chip off">Not using VPN</span>';
    return "<tr><th scope=\"row\">" + esc(a.title) + '</th><td class="muted">' + esc(a.docker ? "Docker" : a.user) + "</td><td>" + chip + "</td>" +
      '<td class="num">' + esc(a.docker ? "" : a.selected && leakIP ? leakIP : a.running ? "" : "Stopped") + "</td>" +
      '<td style="text-align:right"><button type="button" class="switch" role="switch" aria-checked="' + a.selected +
      '" aria-label="' + esc(a.title) + ' uses the VPN" data-action="app" data-name="' + esc(a.name) + '"' +
      (state.canEdit && (!a.docker || a.selected) ? "" : " disabled") + "></button></td></tr>";
  }).join("");
  var table = state.apps.length ? '<section class="card table"><table><thead><tr>' +
    '<th scope="col" style="width:26%">App</th><th scope="col" style="width:22%">Runs as</th><th scope="col" style="width:20%">Status</th>' +
    '<th scope="col" style="width:18%">Public IP</th><th scope="col" style="width:14%;text-align:right">Use VPN</th></tr></thead><tbody>' +
    rows + "</tbody></table></section>"
    : '<p class="muted">No app can use the VPN: only apps that run as their own user are listed.</p>';
  function setting(key, title, text, on, locked) {
    return '<div class="setting"><div class="grow"><b>' + title + '</b><span class="muted">' + text + "</span></div>" +
      '<button type="button" class="switch" role="switch" aria-checked="' + on + '" aria-label="' + title +
      '" data-action="option" data-key="' + key + '"' + (state.canEdit && !locked ? "" : " disabled") + "></button></div>";
  }
  return header("Apps", '<span class="muted">' + used + " of " + state.apps.length + " apps use the VPN</span>") +
    '<div class="content fit stack">' + readOnly() + problem() + table +
    '<section class="card" style="padding:4px 24px">' +
    setting("killSwitch", "Kill switch", "Cuts these apps off the internet if the VPN drops.", state.killSwitch) +
    setting("blockIPv6", "Block IPv6", state.killSwitch ? "Always on with the kill switch." : "Stops these apps from using IPv6 outside the VPN.",
      state.ipv6Blocked, state.killSwitch) +
    '<div class="setting"><div class="grow"><b>Diagnostics</b><span class="muted">A text file for a bug report. ' +
    'It lists the selected apps and hides your keys and public addresses.</span></div>' +
    '<button type="button" class="btn" data-action="diagnostics"' + (state.canEdit ? "" : " disabled") + ">Download diagnostics</button></div></section></div>";
}
