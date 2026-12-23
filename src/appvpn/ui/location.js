// Location: country and city.
import { loadCountries, state, ui } from "./core.js";
import { esc, header, icon, problem, readOnly } from "./parts.js";

export function locationPage() {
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
    return '<button type="button" class="item" role="radio" data-action="country" data-code="' + esc(c.code) + '" aria-checked="' + (c.code === code) + '">' +
      '<span class="code">' + esc(c.code) + '</span><span class="grow">' + esc(c.name) + '</span><span class="muted small">' +
      (c.cities && c.cities.length > 1 ? c.cities.length + " cities" : c.cities && c.cities[0] ? esc(c.cities[0].name) : "") + "</span></button>";
  }).join("");
  var country = ui.countries.filter(function (c) { return c.code === code; })[0];
  var city = ui.pickCountry ? ui.pickCity : state.city;
  var opts = [{ name: "", label: "Fastest server", note: "Recommended" }].concat((country ? country.cities || [] : []).map(function (c) {
    return { name: c.name, label: c.name, note: c.servers + " servers" };
  }));
  var options = opts.map(function (o) {
    return '<button type="button" class="option" role="radio" data-action="city" data-city="' + esc(o.name) + '" aria-checked="' + (o.name === (city || "")) + '">' +
      '<span class="radio"></span><b>' + esc(o.label) + '</b><span class="muted small">' + esc(o.note) + "</span></button>";
  }).join("");
  var target = country ? country.name + (city ? ", " + city : "") : "the fastest server";
  var right = country ? '<section class="card"><div class="lbl">Server</div><div class="place">' + esc(country.name) + "</div>" +
    '<p class="muted">Pick a city, or let the app choose the least busy server.</p><div class="options" role="radiogroup" aria-label="Server">' + options + "</div>" +
    '<div class="grow"></div><button type="button" class="btn primary lg" data-action="connect"' +
    (state.canEdit && !ui.busy ? "" : " disabled") + ">Connect to " + esc(target) + "</button></section>"
    : '<section class="card"><div class="lbl">Server</div><p class="muted">Pick a country.</p>' +
      '<div class="grow"></div><button type="button" class="btn primary lg" data-action="connect"' +
      (state.canEdit && !ui.busy ? "" : " disabled") + ">Connect to the fastest server</button></section>";
  return header("Location", '<span class="muted">' + esc(current) + "</span>") + '<div class="content fit">' + readOnly() + problem() +
    '<div class="cols"><section class="card"><div class="lbl">Countries</div>' +
    '<label class="search">' + icon("search", 16) + '<input type="search" data-action="search" placeholder="Search countries" aria-label="Search countries" value="' +
    esc(ui.search) + '"></label><div class="list" role="radiogroup" aria-label="Countries">' + rows + "</div></section>" + right + "</div></div>";
}
