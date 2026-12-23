// Mockup helper, not shipped. Each page holds one <div class="vpn" data-state="name" data-label="Label">
// per state, inside <main class="frame">. This script shows one state at a time in a 1100x596 frame
// and adds a bar (outside the frame) to pick the state and the theme. The choice is kept in the URL hash:
// page.html#state=blocked&theme=dark
// Add &width=400 for a narrower window. The media queries still see the width of the browser.
(function () {
  "use strict";
  var frame = document.querySelector(".frame");
  var states = Array.prototype.slice.call(frame.querySelectorAll(":scope > [data-state]"));
  var pages = [
    ["index.html", "All pages"], ["signin.html", "Sign in"], ["overview.html", "Overview"],
    ["location.html", "Location"], ["apps.html", "Apps"], ["settings.html", "Settings"],
    ["dialogs.html", "Dialogs"]
  ];

  function read() {
    var out = {};
    location.hash.replace(/^#/, "").split("&").forEach(function (part) {
      var kv = part.split("=");
      if (kv[0]) out[kv[0]] = decodeURIComponent(kv[1] || "");
    });
    return out;
  }

  function apply() {
    var now = read();
    var state = now.state || (states[0] && states[0].dataset.state);
    document.documentElement.classList.toggle("dark", now.theme === "dark");
    frame.classList.toggle("narrow", Number(now.width) > 0);
    frame.style.setProperty("--mock-width", Number(now.width) + "px");
    states.forEach(function (el) { el.hidden = el.dataset.state !== state; });
    bar.querySelectorAll("[data-pick]").forEach(function (b) {
      b.setAttribute("aria-pressed", String(b.dataset.pick === state));
    });
    themeBtn.textContent = now.theme === "dark" ? "Dark" : "Light";
  }

  function go(change) {
    var now = read();
    Object.keys(change).forEach(function (k) { now[k] = change[k]; });
    location.hash = Object.keys(now).map(function (k) { return k + "=" + encodeURIComponent(now[k]); }).join("&");
  }

  var bar = document.createElement("nav");
  bar.className = "mockbar";
  var here = location.pathname.split("/").pop() || "index.html";
  var select = document.createElement("select");
  select.setAttribute("aria-label", "Page");
  pages.forEach(function (p) {
    var o = document.createElement("option");
    o.value = p[0]; o.textContent = p[1]; o.selected = p[0] === here;
    select.appendChild(o);
  });
  select.addEventListener("change", function () {
    var theme = read().theme;
    location.href = select.value + (theme ? "#theme=" + theme : "");
  });
  bar.appendChild(select);
  states.forEach(function (el) {
    var b = document.createElement("button");
    b.type = "button"; b.dataset.pick = el.dataset.state;
    b.textContent = el.dataset.label || el.dataset.state;
    b.addEventListener("click", function () { go({ state: el.dataset.state }); });
    bar.appendChild(b);
  });
  var themeBtn = document.createElement("button");
  themeBtn.type = "button"; themeBtn.className = "mocktheme";
  themeBtn.addEventListener("click", function () { go({ theme: read().theme === "dark" ? "light" : "dark" }); });
  bar.appendChild(themeBtn);
  document.body.insertBefore(bar, document.body.firstChild);

  window.addEventListener("hashchange", apply);
  apply();
})();
