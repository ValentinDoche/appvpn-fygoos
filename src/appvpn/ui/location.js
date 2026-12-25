// Location: country and city. Choosing changes nothing until Connect.
import { fileChosen } from "./dialog.js";
import { noPorts } from "./port.js";
import { NONE, changeError, count, esc, fileButton, header, icon, logo, off, place } from "./parts.js";
import { fileWord, isBrand, isFile, providerName, signKind } from "./providers.js";

const ANY = { country: "", city: "" }; // the provider chooses: a real choice, not a missing one
const isOn = (state) => state.status.state === "connected";

// chosen is what the page shows: the choice in progress, else the saved one.
// A country that the provider no longer has counts as any.
function chosen(state, ui) {
  const u = ui.location, { country, city } = u.country === null ? state : u;
  const found = u.countries.find((c) => c.code === country);
  return found ? { country, city: city || "", name: found.name, cities: found.cities || [], noPort: found.noPort } : ANY;
}

// isCurrent: a reconnection would lead to the same place. The saved location is
// not enough: the VPN may have kept its old one. Any country can't be compared.
function isCurrent(state, choice) {
  const st = state.status;
  return isOn(state) && choice.country !== "" && choice.country === state.country && choice.city === (state.city || "") &&
    choice.name === st.country && (!choice.city || choice.city === st.city);
}

// ofProvider drops what is known of the countries when it is about another
// provider. A list still on its way is then ignored.
function ofProvider(ctx) {
  const u = ctx.ui.location, { provider } = ctx.state;
  if (u.provider !== provider) Object.assign(u, { provider, countries: null, loading: null, error: "", noAnswer: false });
  return u;
}

// load asks for the countries once. After a failure only the user asks again.
async function load(ctx) {
  const u = ofProvider(ctx);
  if (u.loading) return;
  const mine = u.loading = {}, end = { loading: null };
  Object.assign(u, { error: "", noAnswer: false });
  ctx.render();
  try {
    const list = await ctx.request("countries");
    if (list.length) end.countries = list;
    else end.noAnswer = true;
  } catch (e) {
    Object.assign(end, { error: e.message, noAnswer: e.status === 502 }); // else App VPN itself did not answer
  }
  if (u.loading !== mine) return;
  Object.assign(u, end);
  ctx.render();
  reveal();
}

// countryNames loads the list for the pages that name a place. Without it they
// name none: a failure is only shown here.
export async function countryNames(ctx) {
  const u = ofProvider(ctx), { provider } = u;
  if (u.countries || isFile(ctx.state) || !ctx.state.country) return;
  try {
    const list = await ctx.request("countries");
    if (!list.length || u.provider !== provider) return;
    u.countries = list;
    ctx.render();
  } catch { /* asked again when a page opens */ }
}

// reveal scrolls the lists to what is chosen. Never scrollIntoView: it also
// scrolls the page, whose top would be hidden on a phone.
function reveal() {
  for (const el of document.querySelectorAll(".item:has(:checked), .option:has(:checked)")) {
    const list = el.parentElement, row = el.getBoundingClientRect(), box = list.getBoundingClientRect();
    if (row.top < box.top) list.scrollTop -= box.top - row.top;
    else if (row.bottom > box.bottom) list.scrollTop += row.bottom - box.bottom;
  }
}

// ---------- HTML ----------

const card = (title, html, attrs = "") => `<section class="card"${attrs}><h2 class="lbl">${title}</h2>${html}</section>`;
const cols = (...cards) => `<div class="cols">${cards.join("")}</div>`;

function fileCard(state, ui) {
  const name = state.account?.fileName, on = isOn(state);
  const change = !isBrand(state) ? "replace the file" : signKind(state) === "file" ? `create a file for another location at ${esc(providerName(state))}, then replace this one`
    : `get a file for another location from ${esc(providerName(state))}, then replace this one`;
  return `<section class="card filecard" data-region="file"><div class="head">${logo(state.provider, providerName(state), 32)}` +
    `<div class="grow"><b>${esc(name || providerName(state))}</b>${name ? `<span class="muted">${esc(providerName(state))}</span>` : ""}</div>` +
    `${fileButton(state, ui)}</div>` +
    `<dl><dt>Server address</dt><dd class="num">${on && state.status.server ? esc(state.status.server) : NONE}</dd>` +
    `<dt>VPN IP address</dt><dd class="num">${on && state.status.publicIP ? esc(state.status.publicIP) : NONE}</dd></dl>` +
    `<p class="muted">Your ${fileWord(state)} sets the location. To change it, ${change}.</p></section>`;
}

function failed(state, u) {
  const text = !u.noAnswer ? u.error : providerName(state) + " did not send the list. " +
    (isOn(state) ? "Your current connection is not affected." : "Check the internet connection of your NAS, or try again later.");
  return `<section class="card empty" data-region="failed">${icon("warning", 32)}<b data-live="assertive">Can't load the countries</b>` +
    `<p class="muted" data-live="assertive">${esc(text)}</p><button type="button" class="btn primary" data-action="reload" data-key="reload">Try again</button></section>`;
}

function loading() {
  const lines = (row, before, widths) => widths.map((w) => `<div class="${row}"><span class="${before}"></span><span class="skel ${w}"></span></div>`).join("");
  return cols(
    card("Country", '<p class="muted" data-live="polite">Loading countries…</p>' +
      `<div class="list" aria-hidden="true">${lines("item", "code", ["w2", "w3", "w2", "w1", "w3", "w2", "w3", "w1"])}</div>`),
    card("City", `<p class="place"><span class="skel w1 tall"></span></p><div class="options">${lines("option", "radio", ["w2", "w1", "w1", "w2"])}</div>`, ' aria-hidden="true"'));
}

// radio is one row of a list. The native input gives one Tab stop by list, the
// arrows and Space.
function radio(row, action, value, checked, html) {
  return `<label class="${row}"><input type="radio" class="sr" name="${action}" value="${esc(value)}" data-action="${action}" ` +
    `data-key="${action}-${esc(value)}"${checked ? " checked" : ""}>${html}</label>`;
}

function countryRow(value, code, name, note, checked) {
  return radio("item", "country", value, checked, `<span class="code" aria-hidden="true">${code}</span><span class="grow">${esc(name)}</span>` +
    `<span class="muted small">${esc(note)}</span>${checked ? icon("tick", 16) : ""}`);
}

// serversNote is "" when the provider does not count its servers (0).
const serversNote = (servers) => servers > 0 ? count(servers, "server") : "";

const NO_PORTS = "No port forwarding";

// citiesNote names the city of a country that has only one, when all its servers
// are there: without a count, there may be others outside this city.
function citiesNote(cities) {
  if (cities.length === 1) return cities[0].servers > 0 ? cities[0].name : "";
  return cities.length ? count(cities.length, "city", "cities") : "";
}

// countryList: the regions keep the search field out of the refreshes.
function countryList(state, ui) {
  const u = ui.location, q = u.search.trim().toLowerCase(), now = chosen(state, ui).country;
  const found = u.countries.filter((c) => c.name.toLowerCase().includes(q));
  const rows = found.map((c) => countryRow(c.code, esc(c.code), c.name, noPorts(state, c) ? NO_PORTS : citiesNote(c.cities || []), c.code === now)).join("");
  const list = found.length
    ? `<div class="list" role="radiogroup" aria-label="Country" data-region="countries">${q ? "" : countryRow("", icon("globe", 16), "Any country", "Recommended server", now === "")}${rows}</div>`
    : '<div class="empty" data-region="countries"><b data-live="polite">No country found</b><p class="muted">Check the spelling, or clear the search to see all countries.</p>' +
      '<button type="button" class="btn" data-action="clear" data-key="clear">Clear search</button></div>';
  return `<label class="search">${icon("search", 16)}<input type="search" data-action="search" data-key="search" placeholder="Search countries" aria-label="Search countries"></label>` +
    `<div class="alerts in" data-region="found">${q && found.length ? `<p class="muted small" data-live="polite">${count(found.length, "country", "countries")} found</p>` : ""}</div>${list}`;
}

function cityList(state, ui) {
  const now = chosen(state, ui), st = state.status;
  const option = (value, name, note, mark = "") => radio("option", "city", value, value === now.city,
    `<span class="radio" aria-hidden="true"></span><b>${esc(name)}</b>${mark}<span class="muted small">${esc(note)}</span>`);
  const isHere = (city) => isOn(state) && !ui.stale && now.name === st.country && city === st.city;
  const list = now.country === "" ? '<p class="muted">Choose a country to see its cities.</p><div class="grow"></div>'
    : `<p class="place">${esc(now.name)}</p><div class="options" role="radiogroup" aria-label="City in ${esc(now.name)}" data-scroll="cities">` +
      option("", "Recommended server", "Any city") +
      now.cities.map((c) => option(c.name, c.name, !now.noPort && noPorts(state, c) ? NO_PORTS : serversNote(c.servers), isHere(c.name) ? '<span class="chip now">Current</span>' : "")).join("") + "</div>";
  const target = now.country === "" ? "the recommended server" : place({ country: now.name, city: now.city });
  const closed = noPorts(state, now) || noPorts(state, now.cities?.find((c) => c.name === now.city));
  return list + (closed ? '<p class="small" data-live="polite">Port forwarding is not available at this location.</p>' : "") + `<p class="muted small">${state.killSwitch ? "Your apps have no internet access while the VPN changes location."
    : "Your apps may use your home connection while the VPN changes location."}</p>` +
    `<button type="button" class="btn primary lg" data-action="connect" data-key="connect"${isCurrent(state, now) ? " disabled" : off(ui)}>Connect to ${esc(target)}</button>`;
}

function setSearch(ctx, text) {
  ctx.ui.location.search = text;
  ctx.render();
}

export const location = {
  title: "Location",
  // provider: whose countries these are. loading: the request in progress.
  // country null: no choice in progress. "" is any country.
  init: () => ({ provider: null, countries: null, loading: null, error: "", noAnswer: false, search: "", country: null, city: "" }),
  enter(ctx) {
    const u = ofProvider(ctx);
    Object.assign(u, { search: "", country: null, city: "" });
    if (isFile(ctx.state)) return;
    if (!u.countries) return load(ctx);
    ctx.render();
    reveal();
  },
  render(state, ui) {
    const u = ui.location, where = isOn(state) && !ui.stale ? place(state.status) : "";
    const top = header("Location", `<span class="muted" data-region="current">${isFile(state) ? esc(providerName(state)) : where ? "Connected to " + esc(where) : ""}</span>`);
    if (isFile(state)) return top + `<div class="content">${fileCard(state, ui)}</div>`;
    if (!u.countries) return top + `<div class="content fit">${u.error || u.noAnswer ? failed(state, u) : loading()}</div>`;
    return top + `<div class="content fit"><div class="alerts in" data-region="problem">${changeError(ui)}</div>` +
      cols(card("Country", countryList(state, ui)), card("City", cityList(state, ui), ' data-region="city"')) + "</div>";
  },
  on: {
    click: {
      reload(el, ctx) { load(ctx); },
      clear(el, ctx) {
        const field = document.querySelector('[data-key="search"]');
        field.value = "";
        setSearch(ctx, "");
        field.focus();
        reveal();
      },
      async connect(el, ctx) {
        const { country, city } = chosen(ctx.state, ctx.ui); // what the button says
        if (await ctx.change("location", { country, city })) ctx.go("overview");
      }
    },
    change: {
      "replace-file": fileChosen,
      country(el, ctx) {
        Object.assign(ctx.ui.location, { country: el.value, city: "" });
        ctx.render();
      },
      city(el, ctx) {
        Object.assign(ctx.ui.location, { country: chosen(ctx.state, ctx.ui).country, city: el.value });
        ctx.render();
      }
    },
    input: {
      search(el, ctx) { setSearch(ctx, el.value); }
    }
  }
};
