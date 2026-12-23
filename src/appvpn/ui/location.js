// Location: country and city.
import { changeError, count, esc, header, icon, isFile, place } from "./parts.js";

// chosen is what the page shows: the choice being made, else the saved one.
function chosen(state, ui) {
  const u = ui.location;
  return u.country === null ? { country: state.country, city: state.city } : u;
}

async function load(ctx) {
  const u = ctx.ui.location;
  Object.assign(u, { loading: true, error: "" });
  ctx.render();
  try {
    u.countries = await ctx.request("countries");
  } catch (e) {
    u.error = e.message;
  }
  u.loading = false;
  ctx.render();
}

function countries(state, ui) {
  const u = ui.location, q = u.search.toLowerCase(), { country } = chosen(state, ui);
  return u.countries.filter((c) => c.name.toLowerCase().includes(q)).map((c) => {
    const cities = c.cities || [];
    return `<button type="button" class="item" role="radio" aria-checked="${c.code === country}" data-action="country" data-code="${esc(c.code)}" data-key="country-${esc(c.code)}">` +
      `<span class="code">${esc(c.code)}</span><span class="grow">${esc(c.name)}</span>` +
      `<span class="muted small">${cities.length > 1 ? count(cities.length, "city", "cities") : cities[0] ? esc(cities[0].name) : ""}</span>${c.code === country ? icon("tick", 16) : ""}</button>`;
  }).join("");
}

function server(state, ui) {
  const { country: code, city } = chosen(state, ui), country = ui.location.countries.find((c) => c.code === code);
  const connect = (name) => `<div class="grow"></div><button type="button" class="btn primary lg" data-action="connect" data-key="connect"${ui.busy ? " disabled" : ""}>Connect to ${esc(name)}</button>`;
  if (!country) return '<h2 class="lbl">Server</h2><p class="muted">Choose a country.</p>' + connect("the recommended server");
  const option = (name, label, note) => `<button type="button" class="option" role="radio" aria-checked="${name === (city || "")}" data-action="city" data-city="${esc(name)}" data-key="city-${esc(name)}">` +
    `<span class="radio"></span><b>${esc(label)}</b><span class="muted small">${esc(note)}</span></button>`;
  return `<h2 class="lbl">Server</h2><p class="place">${esc(country.name)}</p><div class="options" role="radiogroup" aria-label="Server" data-scroll="cities">` +
    option("", "Recommended server", "") + (country.cities || []).map((c) => option(c.name, c.name, count(c.servers, "server"))).join("") + "</div>" +
    connect(place({ country: country.name, city }));
}

export const location = {
  title: "Location",
  init: () => ({ countries: null, loading: false, error: "", search: "", country: null, city: "" }), // country null: no choice in progress
  enter(ctx) {
    Object.assign(ctx.ui.location, { search: "", country: null, city: "" });
    if (!isFile(ctx.state) && !ctx.ui.location.countries && !ctx.ui.location.loading) load(ctx);
  },
  render(state, ui) {
    const u = ui.location, st = state.status;
    const top = header("Location", `<span class="muted" data-region="current">${st.state === "connected" && place(st) ? "Connected to " + esc(place(st)) : ""}</span>`);
    if (isFile(state)) {
      return top + '<div class="content"><p class="muted">The location comes from your WireGuard file.</p></div>';
    }
    if (!u.countries) {
      return top + `<div class="content" data-region="countries">${u.error
        ? `<p data-live="assertive">${esc(u.error)}</p><div><button type="button" class="btn" data-action="reload" data-key="reload">Try again</button></div>`
        : '<p class="muted" data-live="polite">Loading countries…</p>'}</div>`;
    }
    return top + `<div class="content fit"><div class="alerts in" data-region="problem">${changeError(ui)}</div><div class="cols"><section class="card"><h2 class="lbl">Country</h2>` +
      `<label class="search">${icon("search", 16)}<input type="search" data-action="search" data-key="search" placeholder="Search countries" aria-label="Search countries"></label>` +
      `<div class="list" role="radiogroup" aria-label="Country" data-region="countries">${countries(state, ui)}</div></section>` +
      `<section class="card" data-region="server">${server(state, ui)}</section></div></div>`;
  },
  on: {
    click: {
      reload(el, ctx) { load(ctx); },
      country(el, ctx) { Object.assign(ctx.ui.location, { country: el.dataset.code, city: "" }); ctx.render(); },
      city(el, ctx) {
        Object.assign(ctx.ui.location, { country: chosen(ctx.state, ctx.ui).country, city: el.dataset.city });
        ctx.render();
      },
      async connect(el, ctx) {
        const { country, city } = chosen(ctx.state, ctx.ui);
        if (await ctx.change("location", { country: country || "", city: city || "" })) ctx.go("overview");
      }
    },
    input: {
      search(el, ctx) { ctx.ui.location.search = el.value; ctx.render(); }
    }
  }
};
