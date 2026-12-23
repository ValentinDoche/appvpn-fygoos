// App VPN window: sign-in (provider, then token or file), Overview, Location,
// Apps. State comes from GET api/state every 2 s; changes are POSTs.
(function () {
  "use strict";

  var ICONS = {
    shield: "M12 3l8 3v6c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V6l8-3z",
    check: "M9 12l2 2 4-4",
    overview: "M4 4h7v7H4zM13 4h7v7h-7zM4 13h7v7H4zM13 13h7v7h-7z",
    location: "M12 21s7-6.2 7-12a7 7 0 1 0-14 0c0 5.8 7 12 7 12zM12 11.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z",
    apps: "M4 5h16v4H4zM4 11h16v4H4zM4 17h16v2H4z",
    back: "M15 6l-6 6 6 6",
    search: "M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM20 20l-3.5-3.5",
    tick: "M5 12l5 5 9-10",
    cross: "M10 10l4 4M14 10l-4 4",
    dash: "M6 12h12"
  };
  // Supported now: NordVPN and WireGuard files. The others come later.
  var PROVIDERS = [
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

  var app = document.getElementById("app");
  var state = null, lastJSON = "";
  var failures = 0, loadError = ""; // polls failed in a row, why there is no state yet
  var ui = { step: 1, provider: null, token: "", conf: "", fileName: "", error: "", busy: false,
             countries: null, countriesError: "", search: "", pickCountry: null, pickCity: "" };

  function esc(s) {
    return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function icon(name, size, extra) {
    return '<svg width="' + (size || 18) + '" height="' + (size || 18) + '" viewBox="0 0 24 24" fill="none" ' +
      'stroke="currentColor" stroke-width="' + (extra || 1.8) + '" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
      '<path d="' + ICONS[name] + '"></path></svg>';
  }
  function shield(size, color) {
    return '<svg width="' + size + '" height="' + size + '" viewBox="0 0 24 24" fill="none" stroke="' + color +
      '" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="' +
      ICONS.shield + '"></path><path d="' + ICONS.check + '"></path></svg>';
  }
  function bytes(n) {
    var u = ["B", "KB", "MB", "GB", "TB"], i = 0;
    while (n >= 1000 && i < u.length - 1) { n /= 1000; i++; }
    return (i === 0 ? n : n.toFixed(n < 10 ? 1 : 0)) + " " + u[i];
  }
  function ago(iso) {
    if (!iso) return "";
    var s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000));
    if (s < 60) return s + " s";
    if (s < 3600) return Math.floor(s / 60) + " min";
    return Math.floor(s / 3600) + " h " + Math.floor((s % 3600) / 60) + " min";
  }

  function until(iso) {
    var s = Math.ceil((new Date(iso).getTime() - Date.now()) / 1000);
    return s <= 0 ? "Trying again…" : "Next try in " + (s < 60 ? s + " s" : Math.floor(s / 60) + " min " + s % 60 + " s");
  }

  // Theme: follow FygoOS (same origin through the gateway), else the browser.
  function applyTheme() {
    var dark = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
    try {
      if (window.parent !== window) dark = window.parent.document.body.getAttribute("theme-mode") === "dark";
    } catch (e) { /* not in a FygoOS window */ }
    document.documentElement.classList.toggle("dark", dark);
  }
  function watchTheme() {
    applyTheme();
    try {
      if (window.parent !== window) {
        new MutationObserver(applyTheme).observe(window.parent.document.body, { attributes: true, attributeFilter: ["theme-mode"] });
        return;
      }
    } catch (e) { /* not in a FygoOS window */ }
    if (window.matchMedia) window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change", applyTheme);
  }

  function request(path, body) {
    var opts = body === undefined ? { cache: "no-store" } : {
      method: "POST", cache: "no-store",
      headers: { "Content-Type": "application/json", "X-Requested-With": "appvpn" },
      body: JSON.stringify(body)
    };
    return fetch("api/" + path, opts).then(function (r) {
      return r.ok ? r : r.json().catch(function () { return {}; }).then(function (data) {
        var err = new Error(data.error || "Request failed.");
        err.fromServer = !!data.error;
        throw err;
      });
    });
  }
  function api(path, body) {
    return request(path, body).then(function (r) { return r.json(); });
  }

  function refresh() {
    return api("state").then(function (s) {
      var json = JSON.stringify(s), stale = isStale();
      failures = 0;
      if (json === lastJSON && !stale) return;
      if (state && state.rulesFailed && !s.rulesFailed) ui.error = ""; // it was about these rules
      lastJSON = json;
      state = s;
      render();
    }, function (e) { // keep the last state
      failures++;
      if (!state) loadError = e.fromServer ? e.message : "App VPN is not responding.";
      if (!state || failures === STALE_AFTER) render();
    });
  }
  var STALE_AFTER = 3;
  function isStale() { return failures >= STALE_AFTER; }

  function notice(text, style) {
    return '<p class="notice" role="alert"' + (style ? ' style="' + style + '"' : "") + ">" + esc(text) + "</p>";
  }
  // alerts go on top of every page.
  function alerts() {
    var list = [];
    if (isStale()) list.push("App VPN is not responding. The status below may be out of date.");
    if (state.rulesFailed) {
      list.push(state.signedIn
        ? "The protection rules could not be applied. Apps may not be protected. App VPN keeps trying."
        : "The protection rules could not be removed. Apps may stay blocked. App VPN keeps trying.");
    }
    if (!state.signedIn && state.status.error) list.push(state.status.error);
    if (state.signedIn && state.apps.some(function (a) { return a.recovered && !a.selected; })) {
      list.push("Your app selection was lost. Select your apps again in Apps: until then, the ones that used the VPN stay protected.");
    }
    return list.map(function (text) { return notice(text, "margin:16px 24px 0"); }).join("");
  }

  // change POSTs an action and shows the new state, or the error.
  function change(path, body) {
    ui.busy = true; ui.error = ""; render();
    return api(path, body).then(function (s) {
      ui.busy = false; failures = 0; state = s; lastJSON = JSON.stringify(s); render();
    }).catch(function (e) {
      ui.busy = false; ui.error = e.message; render();
      return refresh(); // the change may be saved all the same
    });
  }

  function downloadDiagnostics() {
    ui.error = "";
    return request("diagnostics", {}).then(function (r) { return r.blob(); }).then(function (blob) {
      var link = document.createElement("a"), url = URL.createObjectURL(blob);
      link.href = url; link.download = "appvpn-diagnostics.txt";
      link.click();
      setTimeout(function () { URL.revokeObjectURL(url); }, 10000);
    }).catch(function () {
      ui.error = "The diagnostics could not be downloaded.";
    }).then(render);
  }

  function page() {
    var h = location.hash.replace("#", "");
    return h === "location" || h === "apps" ? h : "overview";
  }

  function render() {
    if (!state) {
      app.innerHTML = loadError ? '<div class="main"><div class="center">' + notice(loadError) + "</div></div>" : "";
      return;
    }
    var active = document.activeElement;
    if (active && active.tagName === "INPUT" && app.contains(active) && active.type !== "file") return;
    app.innerHTML = state.signedIn ? shell() : signIn();
  }

  // ---------- Sign in ----------
  function signIn() {
    var top = '<div class="top brand">' + shield(26, "var(--accent)") + '<span>App VPN</span><div class="grow"></div>' +
      '<span class="muted">' + (ui.step === 1 ? "Step 1 of 2: provider" : "Step 2 of 2: sign in") + "</span></div>";
    return '<div class="main">' + top + alerts() + '<div class="center">' + (ui.step === 1 ? providerStep() : credentialStep()) + "</div></div>";
  }
  function providerStep() {
    var tiles = PROVIDERS.map(function (p) {
      return '<button type="button" class="tile" data-action="provider" data-id="' + p.id + '"' + (p.ready ? "" : " disabled") + ">" +
        '<span class="mono" aria-hidden="true">' + esc(p.mono) + "</span><b>" + esc(p.name) + "</b>" +
        (p.ready ? "" : '<span class="soon">Coming soon</span>') + "</button>";
    }).join("");
    var edit = state.canEdit ? "" : '<p class="notice">Open App VPN from the FygoOS desktop, as an admin, to sign in.</p>';
    return '<div class="providers">' + edit + '<h1 style="font-size:28px">Choose your VPN provider</h1><div class="grid3">' + tiles + "</div></div>";
  }
  function credentialStep() {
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

  // ---------- Signed in ----------
  function shell() {
    var cur = page(), st = state.status, ok = st.state === "connected";
    var nav = [["overview", "Overview"], ["location", "Location"], ["apps", "Apps"]].map(function (n) {
      return '<a href="#' + n[0] + '" aria-label="' + n[1] + '" title="' + n[1] + '"' +
        (n[0] === cur ? ' aria-current="page"' : "") + ">" + icon(n[0], 20) + "</a>";
    }).join("");
    var label = { connected: "Connected", connecting: "Connecting", error: "Not connected", disconnected: "Not connected" }[st.state];
    var dot = '<span class="dot' + (ok ? "" : " bad") + '" role="img" aria-label="' + label + '" title="' + label +
      '" style="color:var(--' + (ok ? "ok" : "bad") + ')"><span></span></span>';
    var body = cur === "location" ? locationPage() : cur === "apps" ? appsPage() : overviewPage();
    return '<nav class="side" aria-label="App VPN">' + '<div class="logo">' + shield(26, "var(--accent)") + "</div>" + nav +
      '<div class="grow"></div>' + dot + '</nav><div class="main">' + alerts() + body + "</div>";
  }
  function header(title, right) {
    return '<header class="top"><h1>' + title + '</h1><div class="grow"></div>' + (right || "") + "</header>";
  }
  function providerName() {
    return state.provider === "nordvpn" ? "NordVPN" : "WireGuard file";
  }
  function readOnly() {
    return state.canEdit ? "" : '<p class="notice">Open App VPN from the FygoOS desktop, as an admin, to make changes.</p>';
  }
  function problem() {
    var st = state.status, html = "";
    if (st.state === "error") {
      html = '<p class="notice" role="alert">' + esc(st.error) +
        (st.retryAt ? ' <span aria-live="off" data-until="' + esc(st.retryAt) + '">' + until(st.retryAt) + "</span>" : "") + "</p>";
    }
    return html + (ui.error ? notice(ui.error) : "");
  }
  // trying says what a connection in progress is doing.
  function trying(st) {
    if (!st.attempt) return "Waiting for " + st.server; // the tunnel was repaired
    return (st.server ? "Trying " + st.server : "Looking for a server") + ", attempt " + st.attempt;
  }

  function overviewPage() {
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

  function chart(sp) {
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

  function locationPage() {
    var st = state.status;
    var current = st.state === "connected" ? "Connected to " + [st.country, st.city].filter(Boolean).join(", ") : "";
    if (state.provider !== "nordvpn") {
      return header("Location") + '<div class="content">' +
        '<p class="muted">The location comes from your WireGuard file. Disconnect and choose another file to change it.</p></div>';
    }
    if (!ui.countries) {
      loadCountries();
      return header("Location", '<span class="muted">' + esc(current) + "</span>") + '<div class="content"><p class="muted">' +
        esc(ui.countriesError || "Loading the countries…") + "</p></div>";
    }
    var code = ui.pickCountry || state.country || "";
    var q = ui.search.toLowerCase();
    var rows = ui.countries.filter(function (c) { return !q || c.name.toLowerCase().indexOf(q) >= 0; }).map(function (c) {
      return '<button type="button" data-action="country" data-code="' + esc(c.code) + '" aria-pressed="' + (c.code === code) + '">' +
        '<span class="code">' + esc(c.code) + '</span><span class="grow">' + esc(c.name) + '</span><span class="muted small">' +
        (c.cities && c.cities.length > 1 ? c.cities.length + " cities" : c.cities && c.cities[0] ? esc(c.cities[0].name) : "") + "</span></button>";
    }).join("");
    var country = ui.countries.filter(function (c) { return c.code === code; })[0];
    var city = ui.pickCountry ? ui.pickCity : state.city;
    var opts = [{ name: "", label: "Fastest server", note: "Recommended" }].concat((country ? country.cities || [] : []).map(function (c) {
      return { name: c.name, label: c.name, note: c.servers + " servers" };
    }));
    var options = opts.map(function (o) {
      return '<button type="button" class="option" data-action="city" data-city="' + esc(o.name) + '" aria-pressed="' + (o.name === (city || "")) + '">' +
        '<span class="radio"></span><b>' + esc(o.label) + '</b><span class="muted small">' + esc(o.note) + "</span></button>";
    }).join("");
    var target = country ? country.name + (city ? ", " + city : "") : "the fastest server";
    var right = country ? '<section class="card"><div class="lbl">Server</div><div class="place">' + esc(country.name) + "</div>" +
      '<p class="muted">Pick a city, or let the app choose the least busy server.</p><div class="options">' + options + "</div>" +
      '<div class="grow"></div><button type="button" class="btn primary" data-action="connect" style="height:44px"' +
      (state.canEdit && !ui.busy ? "" : " disabled") + ">Connect to " + esc(target) + "</button></section>"
      : '<section class="card"><div class="lbl">Server</div><p class="muted">Pick a country.</p>' +
        '<div class="grow"></div><button type="button" class="btn primary" data-action="connect" style="height:44px"' +
        (state.canEdit && !ui.busy ? "" : " disabled") + ">Connect to the fastest server</button></section>";
    return header("Location", '<span class="muted">' + esc(current) + "</span>") + '<div class="content fit">' + readOnly() + problem() +
      '<div class="cols"><section class="card"><div class="lbl">Countries</div>' +
      '<label class="search">' + icon("search", 16, 2) + '<input type="search" data-action="search" placeholder="Search countries" aria-label="Search countries" value="' +
      esc(ui.search) + '"></label><div class="list">' + rows + "</div></section>" + right + "</div></div>";
  }

  function loadCountries() {
    if (ui.loading) return;
    ui.loading = true;
    api("countries").then(function (list) { ui.countries = list; })
      .catch(function (e) { ui.countriesError = e.message; })
      .then(function () { ui.loading = false; render(); });
  }

  function appsPage() {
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

  // ---------- Events ----------
  app.addEventListener("click", function (e) {
    var el = e.target.closest("[data-action]");
    if (!el || el.disabled) return;
    var a = el.getAttribute("data-action");
    if (a === "provider") {
      ui.provider = PROVIDERS.filter(function (p) { return p.id === el.getAttribute("data-id"); })[0];
      ui.step = 2; ui.error = ""; ui.conf = ""; ui.fileName = ""; render();
      var t = document.getElementById("token");
      if (t) t.focus();
    } else if (a === "back") {
      ui.step = 1; ui.error = ""; render();
    } else if (a === "signout") {
      ui.countries = null; ui.step = 1;
      change("signout", {});
    } else if (a === "reconnect") {
      change("reconnect", {});
    } else if (a === "leaktest") {
      change("leaktest", {});
    } else if (a === "diagnostics") {
      el.disabled = true;
      downloadDiagnostics();
    } else if (a === "country") {
      ui.pickCountry = el.getAttribute("data-code"); ui.pickCity = ""; render();
    } else if (a === "city") {
      if (!ui.pickCountry) ui.pickCountry = state.country;
      ui.pickCity = el.getAttribute("data-city"); render();
    } else if (a === "connect") {
      var code = ui.pickCountry !== null ? ui.pickCountry : state.country;
      var city = ui.pickCountry !== null ? ui.pickCity : state.city;
      change("location", { country: code || "", city: city || "" }).then(function () {
        ui.pickCountry = null; location.hash = "overview";
      });
    } else if (a === "app") {
      change("apps", { name: el.getAttribute("data-name"), on: el.getAttribute("aria-checked") !== "true" });
    } else if (a === "option") {
      var body = {};
      body[el.getAttribute("data-key")] = el.getAttribute("aria-checked") !== "true";
      change("options", body);
    }
  });
  app.addEventListener("change", function (e) {
    if (e.target.getAttribute("data-action") !== "file" || !e.target.files[0]) return;
    var file = e.target.files[0];
    if (file.size > 32768) { ui.error = "This file is too large for a WireGuard configuration."; render(); return; }
    file.text().then(function (text) { ui.conf = text; ui.fileName = file.name; ui.error = ""; render(); });
  });
  app.addEventListener("input", function (e) {
    if (e.target.id === "token") { ui.token = e.target.value; return; }
    if (e.target.getAttribute("data-action") !== "search") return;
    ui.search = e.target.value;
    var pos = e.target.selectionStart;
    e.target.blur(); render();
    var s = app.querySelector('[data-action="search"]');
    if (s) { s.focus(); s.setSelectionRange(pos, pos); }
  });
  app.addEventListener("submit", function (e) {
    e.preventDefault();
    var p = ui.provider, body = { provider: p.id };
    if (p.id === "wireguard") {
      if (!ui.conf) { ui.error = "Choose a WireGuard file."; render(); return; }
      body.conf = ui.conf;
    } else {
      body.token = (document.getElementById("token") || {}).value || "";
      if (!body.token.trim()) { ui.error = "Paste your access token."; render(); return; }
    }
    document.activeElement.blur();
    change("signin", body).then(function () {
      if (state && state.signedIn) { ui.step = 1; ui.conf = ""; ui.token = ""; location.hash = "overview"; }
    });
  });
  window.addEventListener("hashchange", render);

  watchTheme();
  refresh();
  setInterval(refresh, 2000);
  setInterval(function () { // the countdown alone: a full render each second would lose the focus
    var el = app.querySelector("[data-until]");
    if (el) el.textContent = until(el.getAttribute("data-until"));
  }, 1000);
  // Durations ("Connected for") change without a state change.
  setInterval(function () { if (state && state.signedIn) { lastJSON = ""; } }, 30000);
})();
