// The forwarded port: its card in Settings, its row on Overview, and qBittorrent.
// The state has portForward only with a provider that can forward ports. Texts:
// design/COPY.md, 3.4 and 3.8. Never "open" nor "reachable": nothing proves it.
import { esc, fieldError, icon, off, option, setCard, toggle } from "./parts.js";
import { control, focusBack, forAWhile, toClipboard } from "./page.js";

// noPorts: the user wants a port, and place (a country or a city) has none.
export function noPorts(state, place) { return !!state.portForward?.on && !!place?.noPort; }

// copyButton of the port. mine: the values of its page, with portCopy.
function copyButton(mine) {
  const done = mine.portCopy, label = !done ? "Copy" : done.ok ? "Copied" : "Can't copy";
  return `<button type="button" class="link" data-action="copy-port" data-key="copy-port"${done ? "" : ' aria-label="Copy port"'}>${label}</button>` +
    (done ? `<span class="sr" data-live="polite">${done.ok ? "Port copied" : "Can't copy here. Enter the port by hand."}</span>` : "");
}

// portRow is the end of the Connection card, "" without a port.
export function portRow(state, ui) {
  const { state: now, port, taken } = state.portForward || {};
  if (now !== "active") return "";
  return `<dt>Port</dt><dd class="num port">${taken ? esc(port) + ", kept closed" : `<span>${esc(port)}</span>${copyButton(ui.overview)}`}</dd>`;
}

// ---------- Settings ----------

// line is one sentence about a switch. tone: "" (muted), ok or warn.
function line(text, { tone = "", action = "" } = {}) {
  const sign = { ok: "tick", warn: "warning" }[tone];
  return `<div class="says${tone ? " " + tone : ""}">${sign ? icon(sign, 16) : ""}<p data-live="polite">${esc(text)}</p>${action}</div>`;
}

const link = (page, label) => `<a class="link" href="#${page}" data-key="port-${page}">${label}</a>`;

function portSays(state, ui) {
  const { state: now, port, app, taken, error, qbittorrent } = state.portForward;
  switch (now) {
    case "waiting": return line("Waiting for the VPN.");
    case "asking": return line("Asking for a port…");
    case "failed": return line(error, { tone: "warn" });
    case "unavailable": return state.country
      ? line("Not available at this location.", { tone: "warn", action: link("location", "Change location") })
      : line("This server can't give a port.", { tone: "warn",
        action: `<button type="button" class="link" data-action="reconnect" data-key="port-reconnect"${off(ui)}>Reconnect</button>` });
    case "active": break;
    default: return "";
  }
  return `<div class="line"><p class="num" data-live="polite"><b>Port ${esc(port)}</b></p>${copyButton(ui.settings)}</div>` +
    (taken ? line("Another program uses this port, so it is kept closed. Turn this off and on for another port.", { tone: "warn", action: link("apps", "Choose apps") })
      : app ? line(app + " uses this port.", { tone: "ok" })
        : qbittorrent.on ? "" : line("No app uses this port yet. Enter it in your app."));
}

// qbtSays is "" when the port has said it all: one line when all is well.
function qbtSays({ state: now }, { app, taken }) {
  switch (now) {
    case "setting": return line("Setting the port in qBittorrent…");
    case "set": return app || taken ? "" : line("The port is set in qBittorrent.", { tone: "ok" });
    case "no_answer": return line("qBittorrent does not answer. Check the address, and that it is running.", { tone: "warn" });
    case "login_needed": return line("qBittorrent asks for a password, which App VPN can't give. Enter the port by hand: " +
      "Tools › Options › Connection › Port used for incoming connections.", { tone: "warn" });
    case "not_qbittorrent": return line("This address is not the one of qBittorrent.", { tone: "warn" });
    case "not_chosen": return line("The program at this address is not a chosen app.",
      { tone: "warn", action: taken ? "" : link("apps", "Choose apps") });
    default: return "";
  }
}

// What is typed stays in the field: value is the saved address only. Save is
// there while the field has another one.
function addressForm({ address }, ui) {
  const { addressError, addressChanged } = ui.settings;
  return '<form class="field qbt" data-action="save-qbt" novalidate><label for="qbt-address">qBittorrent address</label>' +
    '<div class="line"><input class="input grow" id="qbt-address" type="text" inputmode="url" autocomplete="off" autocapitalize="none" autocorrect="off" spellcheck="false" ' +
    `data-action="qbt-address" data-key="qbt-address" value="${esc(address)}"${addressError ? ' aria-describedby="qbt-address-error" aria-invalid="true"' : ""}>` +
    `${addressChanged ? `<button type="submit" class="btn" data-key="save-qbt"${off(ui)}>Save</button>` : ""}</div>${fieldError("qbt-address-error", addressError)}</form>`;
}

// portCard is "" with a provider that can't forward ports.
export function portCard(state, ui) {
  const pf = state.portForward;
  if (!pf) return "";
  const { on, qbittorrent: qbt } = pf;
  return setCard("port", "Port forwarding",
    '<div class="part"><div class="setting"><span class="grow muted" id="portForward-text">Lets other people reach a chosen app.</span>' +
    `${toggle(ui, "portForward", "port-title", "portForward-text", on)}</div>${on ? portSays(state, ui) : ""}</div>` +
    (on ? `<div class="part">${option(ui, "qbittorrent", "Set it in qBittorrent", "Also turns off UPnP in qBittorrent.", qbt.on)}` +
      `${qbt.on ? qbtSays(qbt, pf) + addressForm(qbt, ui) : ""}</div>` : ""));
}

// ---------- Actions ----------

// copyPort is for both pages: page is where the button is.
export const copyPort = (page) => async (el, ctx) => {
  const mine = ctx.ui[page], { port } = ctx.state.portForward || {};
  if (port) forAWhile(ctx, mine, "portCopy", { ok: await toClipboard(String(port)) });
};

async function saveAddress(ctx) {
  const mine = ctx.ui.settings, typed = () => control("qbt-address")?.value.trim(), address = typed(); // it may change during the request
  if (ctx.ui.busy || !mine.addressChanged) return; // Enter in a field that has not changed
  mine.addressError = address ? "" : "Enter the address of qBittorrent.";
  if (address) {
    try {
      await ctx.send("qbittorrent", { on: true, address });
      const field = control("qbt-address"), saved = ctx.state?.portForward?.qbittorrent.address;
      if (field && saved && typed() === address) field.value = saved; // as the server wrote it
      mine.addressChanged = !!saved && typed() !== saved;
    } catch (e) {
      if (typed() === address) mine.addressError = e.message; // else it is about what is no longer there
      ctx.refresh(); // without an answer, it may be saved all the same
    }
  }
  ctx.render();
  focusBack("qbt-address", ["save-qbt"]); // Save is gone, or the field has an error
}

// turn sends a switch of the card. What is typed goes with the field, once the
// change worked: after a failure both are still there.
async function turn(ctx, path, body) {
  const mine = ctx.ui.settings;
  if (!await ctx.change(path, body)) return;
  Object.assign(mine, { addressChanged: false, addressError: "" });
  ctx.render();
}

// portActions are those of the card, for the "on" of Settings.
export const portActions = {
  click: {
    portForward(el, ctx) { return turn(ctx, "options", { portForward: !ctx.state.portForward?.on }); },
    qbittorrent(el, ctx) { return turn(ctx, "qbittorrent", { on: !ctx.state.portForward?.qbittorrent.on }); },
    reconnect(el, ctx) { ctx.change("reconnect"); },
    "copy-port": copyPort("settings")
  },
  input: {
    "qbt-address"(el, ctx) {
      const mine = ctx.ui.settings, addressChanged = el.value.trim() !== ctx.state.portForward?.qbittorrent.address;
      if (!mine.addressError && mine.addressChanged === addressChanged) return;
      Object.assign(mine, { addressChanged, addressError: "" });
      ctx.render();
    }
  },
  submit: { "save-qbt"(el, ctx) { saveAddress(ctx); } }
};
