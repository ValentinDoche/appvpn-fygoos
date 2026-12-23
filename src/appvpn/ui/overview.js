// Overview: the status banner, then connection, speed, apps and leak test.
// Every text, and when it may be shown: design/COPY.md, 3.3 to 3.5 and 5.
import { NONE, agoTime, appChip, banner, bytes, changeError, count, countdown, esc, header, icon, isFile, place, since, status } from "./parts.js";

const isOn = (state) => state.status.state === "connected";
const isConnecting = (state) => state.status.state === "connecting";
const off = (ui) => ui.busy || ui.stale ? " disabled" : "";

function button(action, label, ui, tone = " primary") {
  return `<button type="button" class="btn${tone}" data-action="${action}" data-key="${action}"${off(ui)}>${label}</button>`;
}

// goTo is a link of the banner. The key is not the one of the same link in a card.
function goTo(page, label) { return `<a class="btn primary" href="#${page}" data-key="banner-${page}">${label}</a>`; }

// ---------- Banner ----------

// chosenPlace is "France, Paris" before the VPN is connected. The state has only
// the code of the chosen country: "" when its name is not known.
function chosenPlace(state, ui) {
  if (state.status.country) return place(state.status);
  const country = (ui.overview.countries || []).find((c) => c.code === state.country);
  return country ? place({ country: country.name, city: state.city }) : "";
}

// inUse counts the chosen apps that run, those to choose again included.
function inUse(state) { return state.apps.filter((a) => a.running && (a.selected || a.recovered)).length; }

// about ends a sentence with what happens to these apps: one or many.
function about(n, one, many) { return n ? n + " " + (n === 1 ? one : many) : "None of your chosen apps is running."; }
const noAccess = (n, end) => about(n, `app has no internet access ${end}`, `apps have no internet access ${end}`);

function leakFound({ leak, ipv6Blocked }) {
  const found = "The leak test found that ";
  if (leak && !leak.error) {
    if (leak.homeIP) return `${found}${leak.app} shows your home IP address.`;
    if (leak.dnsLeak) return `${found}the DNS requests of ${leak.app} use your home connection.`;
    if (leak.ipv6 && ipv6Blocked) return `${found}${leak.app} can use IPv6 outside the VPN.`;
  }
  return "The last leak test found a leak. Run the test again.";
}

// problem is why the VPN is down: the sentence, and what the user can do.
function problem(state, ui) {
  const st = state.status, where = chosenPlace(state, ui);
  switch (st.code) {
    case "bad_credentials":
      return { text: st.error, action: goTo("settings", "Update token") };
    case "no_server":
      if (!state.country) break;
      return { text: where ? `No server is available in ${where}. Choose another location.` : st.error, action: goTo("location", "Change location") };
    case "invalid_file": case "file_too_large": case "file_no_endpoint": case "file_many_peers":
      return { text: st.error, action: goTo("settings", "Replace file") };
  }
  // The usual case has a text of its own: down.
  return { text: st.error || "", down: !st.error || st.code === "no_handshake" && !isFile(state), action: button("reconnect", "Reconnect", ui) };
}

// say is the sentence and the button of the banner, for the word of the server.
function say(state, ui) {
  const st = state.status, n = inUse(state), killSwitchOn = button("killon", "Turn on the kill switch", ui, "");
  if (state.rulesFailed || state.protection === "unknown") {
    return { text: st.code === "rules_failed" || !state.rulesFailed ? st.error
      : "The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center." };
  }
  const why = isOn(state) || isConnecting(state) ? null : problem(state, ui);
  if (state.protection === "none") {
    return why && why.text ? why : { text: "Choose the apps that should use it.", action: goTo("apps", "Choose apps") };
  }
  if (state.protection === "exposed") {
    if (isOn(state) || state.killSwitch) return { text: leakFound(state) };
    if (isConnecting(state)) {
      return { text: "The VPN is connecting and the kill switch is off. " + about(n, "app may use your home connection.", "apps may use your home connection."), action: killSwitchOn };
    }
    // The kill switch comes first: it protects now, then the banner has the other button.
    return { text: (why.down ? "The VPN is down and the kill switch is off." : why.text) + " " +
      about(n, "app uses your home connection.", "apps use your home connection."), action: killSwitchOn };
  }
  if (isOn(state)) {
    const where = isFile(state) ? "" : place(st);
    return { text: about(n, "app uses the VPN", "apps use the VPN") + (n ? (where ? " in " + where : "") + "." : "") };
  }
  if (isConnecting(state)) {
    const where = chosenPlace(state, ui);
    const doing = st.reconnecting ? "Reconnecting." : isFile(state) ? "Connecting with your WireGuard file." : where ? `Connecting to ${where}.` : "Connecting.";
    return { text: doing + " " + noAccess(n, "until the VPN is connected.") };
  }
  return why.down ? { text: "The VPN is down. " + noAccess(n, "until it is back."), action: why.action } : why;
}

function bannerOf(state, ui) {
  const s = status(state, ui);
  if (ui.stale) {
    return banner({ status: s, text: "App VPN is not responding.", next: `The information below is from ${agoTime(ui.updatedAt)}.`,
      action: '<button type="button" class="btn primary" data-action="retry" data-key="retry">Try again</button>' });
  }
  const { text, action } = say(state, ui), { retryAt } = state.status;
  return banner({ status: s, text, action, spinning: isConnecting(state) && ["warn", "bad"].includes(s.tone), next: retryAt ? countdown(retryAt) : "" });
}

// ---------- Cards ----------

function connection(state, ui) {
  const st = state.status, on = isOn(state), file = isFile(state);
  const title = file ? state.account?.fileName || "WireGuard file"
    : on ? place(st) || st.server
      : chosenPlace(state, ui) || (state.country ? state.city : "Recommended server");
  const link = file ? '<a class="link" href="#settings" data-key="replace-file">Replace file</a>' : '<a class="link" href="#location" data-key="change-location">Change location</a>';
  return `<div class="row"><h2 class="lbl">Connection</h2>${link}</div><p class="place">${title ? esc(title) : NONE}</p><dl>` +
    `<dt>VPN IP address</dt><dd class="num">${on && st.publicIP ? esc(st.publicIP) : NONE}</dd>` +
    `<dt>${file ? "Server address" : "Server"}</dt><dd>${on ? esc(st.server) : isConnecting(state) ? esc(trying(st, file)) : NONE}</dd>` +
    `<dt>Connected for</dt><dd>${on ? since(st.since) : NONE}</dd></dl>`;
}

// trying says what a connection in progress is doing. Without an attempt, the
// connection was repaired and the server has to answer.
function trying(st, file) {
  if (!st.attempt) return "Waiting for " + (file || !st.server ? "the VPN server" : st.server);
  return (file ? "Connecting" : st.server ? "Trying " + st.server : "Looking for a server") + ", attempt " + st.attempt;
}

function speed(state) {
  const on = isOn(state), sent = on && state.totalDown + state.totalUp > 0;
  const [down, up] = sent && state.speed.at(-1) || [0, 0], value = (n) => on ? bytes(n) + "/s" : NONE;
  const [label, text] = sent ? ["Speed over the last 10 minutes", `Last 10 minutes. This connection: ${bytes(state.totalDown)} down, ${bytes(state.totalUp)} up.`]
    : on ? ["No traffic yet", "No traffic yet."]
      : ["No traffic: the VPN is not connected", "The speed appears here when the VPN is connected."];
  return '<h2 class="lbl">Speed</h2><div class="speeds">' +
    `<div><div class="legend"><i></i>Download</div><div class="v num">${value(down)}</div></div>` +
    `<div><div class="legend"><i class="up"></i>Upload</div><div class="v num">${value(up)}</div></div></div>` +
    chart(sent ? state.speed : [], label) + `<p class="muted small">${text}</p>`;
}

function chart(samples, label) {
  const w = 320, h = 96, max = Math.max(1, ...samples.flat());
  const path = (k) => samples.map((s, i) =>
    (i ? "L" : "M") + (i * w / (samples.length - 1)).toFixed(1) + " " + (h - 2 - s[k] / max * (h - 8)).toFixed(1)).join("");
  const lines = samples.length < 2 ? "" : `<path class="area" d="${path(0)}L${w} ${h}L0 ${h}Z"></path><path class="down" d="${path(0)}"></path><path class="upl" d="${path(1)}"></path>`;
  return `<svg class="chart" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none" role="img" aria-label="${label}"><path class="gl" d="M0 24H320M0 60H320M0 95H320"></path>${lines}</svg>`;
}

function appsCard(state, ui) {
  const rows = state.apps.map((a) => `<div><b class="grow">${esc(a.title)}</b>${appChip(a, ui)}</div>`).join("");
  return '<div class="row"><h2 class="lbl">Apps</h2><a class="link" href="#apps" data-key="manage-apps">Manage apps</a></div>' +
    (rows ? `<div class="applist" data-scroll="apps">${rows}</div>`
      : '<p class="verdict">No app can use the VPN yet</p><p class="muted">Apps with full access to the NAS can\'t use it. Install another app from the App Center and it will appear here.</p>');
}

// ---------- Leak test ----------

const OLD = { no_leak: "No leak at the last test", leak: "Leak at the last test", inconclusive: "Last test not conclusive" };

// leakView is what the card shows: a verdict, then a sentence or the 4 rows,
// which do not fit together. result: { at, app } of the test shown.
function leakView(state, ui) {
  const on = isOn(state), leak = state.leak && (on || !state.leak.error) ? state.leak : null, last = state.lastLeak;
  if (ui.testing || state.leakRunning) return { icon: "spinner", title: "Testing…", text: "This takes up to 40 s.", live: true };
  if (!state.apps.some((a) => (a.selected || a.recovered) && !a.missing)) {
    return { title: "No app to test", text: "Choose at least one app first. The test runs as one of your apps.", cannot: true };
  }
  if (!leak && !on) {
    if (last && Object.hasOwn(OLD, last.verdict)) {
      return { tone: "muted", title: OLD[last.verdict], text: "The VPN was connected then. You can test again when it is back.", result: last };
    }
    return { title: "Not tested yet", text: isConnecting(state) ? "You can test when the VPN is connected." : "The VPN is down. You can test when it is connected again." };
  }
  if (!leak) return { title: "Not tested yet", text: "Checks what websites see when an app uses the VPN: its IP address, DNS and IPv6. Takes up to 40 s." };
  if (leak.error) return { title: "The test could not run", text: "Try again. If it happens again, download the diagnostics in Settings.", again: true, live: true };
  return { result: leak, live: true, ...verdict(state, ui, leak) };
}

function verdict(state, ui, leak) {
  const rows = leakRows(state, leak);
  if (leak.blocked) return { tone: "warn", icon: "lock", title: "Blocked", text: `${leak.app} has no internet access while the VPN is down.`, rows: rows.slice(0, 3) };
  if (leak.noLeak) return { tone: "ok", icon: "tick", title: "No leak found", rows };
  if (leak.inconclusive) {
    if (leak.ipv6 && !state.ipv6Blocked) {
      return { tone: "warn", icon: "warning", title: "IPv6 is not blocked", text: `${leak.app} can use your home IPv6 address, outside the VPN.`,
        action: button("blockipv6", "Block IPv6", ui, "") };
    }
    return { icon: "question", title: "Test not conclusive", text: "No leak was seen, but App VPN could not confirm every result. " +
      (isFile(state) ? "This can happen each time with a WireGuard file that uses a public DNS server." : "Run the test again.") };
  }
  const { homeIP, dnsLeak } = leak, ipv6 = leak.ipv6 && state.ipv6Blocked;
  const title = homeIP && dnsLeak && !ipv6 ? "IP address and DNS leak found"
    : homeIP + dnsLeak + ipv6 !== 1 ? "Leak found"
      : homeIP ? "IP address leak found" : dnsLeak ? "DNS leak found" : "IPv6 leak found";
  return { tone: "bad", icon: "warning", title, rows };
}

// leakRows: [name, value, bad].
function leakRows(state, leak) {
  return [
    ["IP address", !leak.ip ? "None" : leak.homeIP ? leak.ip + ", your home IP address" : [leak.ip, leak.country].filter(Boolean).join(", "), leak.homeIP],
    ["DNS", leak.dnsLeak ? "Goes outside the VPN" : leak.resolver ? "Goes through the VPN" : leak.dns ? "Not confirmed" : "No answer", leak.dnsLeak],
    ["IPv6", leak.ipv6 ? "Not blocked" : state.ipv6Blocked ? "Blocked" : "Not available", leak.ipv6],
    ["Kill switch", state.killSwitch ? "On" : "Off"]
  ];
}

function leakCard(state, ui) {
  const v = leakView(state, ui), testing = v.icon === "spinner";
  const label = testing ? "Testing…" : v.result || v.again ? "Run again" : "Run test";
  const cannot = testing || v.cannot || !isOn(state) || off(ui);
  return `<div class="row"><h2 class="lbl">Leak test</h2><div class="grow"></div>` +
    (v.result ? `<span class="muted small">Tested with ${esc(v.result.app)}, ${agoTime(v.result.at)}</span>` : "") +
    `<button type="button" class="link" data-action="leaktest" data-key="leaktest"${cannot ? " disabled" : ""}>${label}</button></div>` +
    `<p class="verdict${v.tone ? " " + v.tone : ""}"${v.live ? ' data-live="polite"' : ""}>${v.icon ? icon(v.icon, 20) : ""}${v.title}</p>` +
    (v.text ? `<p class="muted">${esc(v.text)}</p>` : "") + (v.action ? `<div>${v.action}</div>` : "") +
    (v.rows ? `<dl>${v.rows.map(([name, value, bad]) => `<dt>${name}</dt><dd${bad ? ' class="bad"' : ""}>${bad ? icon("warning", 16) : ""}${esc(value)}</dd>`).join("")}</dl>` : "");
}

export const overview = {
  title: "Overview",
  ownStatus: true,
  init: () => ({ countries: null }),
  // The names of the countries. Without them the texts name no place.
  async enter(ctx) {
    const u = ctx.ui.overview;
    if (u.countries || isFile(ctx.state) || !ctx.state.country) return;
    try {
      u.countries = await ctx.request("countries");
      ctx.render();
    } catch { /* asked again when the page opens */ }
  },
  render(state, ui) {
    const top = bannerOf(state, ui), card = (name, html) => `<section class="card" data-region="${name}">${html}</section>`;
    return header("Overview", `<span class="muted">${isFile(state) ? "WireGuard file" : "NordVPN · WireGuard"}</span>` +
      `<span data-region="reconnect">${top.includes('data-action="reconnect"') ? "" : button("reconnect", "Reconnect", ui, "")}</span>`) +
      `<div class="content fit"><div data-region="banner">${top}</div><div class="alerts in" data-region="problem">${changeError(ui)}</div>` +
      `<div class="grid2${ui.stale ? " stale" : ""}">${card("connection", connection(state, ui))}${card("speed", speed(state))}` +
      `${card("apps", appsCard(state, ui))}${card("leak", leakCard(state, ui))}</div></div>`;
  },
  on: {
    click: {
      reconnect(el, ctx) { ctx.change("reconnect"); },
      killon(el, ctx) { ctx.change("options", { killSwitch: true }); },
      blockipv6(el, ctx) { ctx.change("options", { blockIPv6: true }); },
      leaktest(el, ctx) { ctx.change("leaktest"); }
    }
  }
};
