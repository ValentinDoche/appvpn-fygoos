// The forwarded port: its card in Settings, its row on Overview, and qBittorrent.
// The state has portForward only with a provider that can forward ports. Texts:
// design/COPY.md, 3.4 and 3.8. Never "open" nor "reachable": nothing proves it.
import { esc, fieldError, icon, off, option, providerName, setCard } from "./parts.js";
import { control, focusBack, forAWhile, toClipboard } from "./page.js";

// noPorts: the user wants a port, and place (a country or a city) has none.
export function noPorts(state, place) { return !!state.portForward?.on && !!place?.noPort; }

// copyButton of the port. mine: the values of its page, with portCopy.
function copyButton(mine, look) {
  const done = mine.portCopy, label = !done ? "Copy" : done.ok ? "Copied" : "Can't copy";
  return `<button type="button" class="${look}" data-action="copy-port" data-key="copy-port"${done ? "" : ' aria-label="Copy port"'}>${label}</button>` +
    (done ? `<span class="sr" data-live="polite">${done.ok ? "Port copied" : "Can't copy here. Enter the port by hand."}</span>` : "");
}

// portRow is the end of the Connection card, "" without a port.
export function portRow(state, ui) {
  const { state: now, port, taken } = state.portForward || {};
  if (now !== "active") return "";
  return `<dt>Port</dt><dd class="num port">${taken ? esc(port) + ", kept closed" : `<span>${esc(port)}</span>${copyButton(ui.overview, "link")}`}</dd>`;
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
    case "waiting": return line("The port appears here when the VPN is connected.");
    case "asking": return line(`Asking ${providerName(state)} for a port…`);
    case "failed": return line(error, { tone: "warn" });
    case "unavailable": return state.country
      ? line("Port forwarding is not available at this location.", { tone: "warn", action: link("location", "Change location") })
      : line("This server can't give a port. Reconnect to use another one.", { tone: "warn",
        action: `<button type="button" class="link" data-action="reconnect" data-key="port-reconnect"${off(ui)}>Reconnect</button>` });
    case "active": break;
    default: return "";
  }
  return `<div class="line"><p class="grow" data-live="polite">Your port is <b class="num">${esc(port)}</b>.</p>${copyButton(ui.settings, "btn copyport")}</div>` +
    (taken ? line(`Another program uses port ${port}, so App VPN keeps it closed. If it is one of your apps, choose it in Apps. To get another port, turn this option off, then on.`,
      { tone: "warn", action: link("apps", "Choose apps") })
      : app ? line(app + " uses this port.", { tone: "ok" })
        : line("No app uses this port yet." + (qbittorrent.on ? "" : " Enter it in your app, as the port for incoming connections.")));
}

function qbtSays({ state: now, address }, taken) {
  switch (now) {
    case "waiting": return line("App VPN sets the port when it has one.");
    case "setting": return line("Setting the port in qBittorrent…");
    case "set": return line("The port is set in qBittorrent.", { tone: "ok" });
    case "no_answer": return line(`qBittorrent does not answer at ${address}. Check that it is running, and its address. App VPN keeps trying.`, { tone: "warn" });
    case "login_needed": return line("qBittorrent asks for a password, and App VPN can't sign in to it. Enter the port by hand in qBittorrent: " +
      "Tools › Options › Connection › Port used for incoming connections.", { tone: "warn" });
    case "not_qbittorrent": return line(`The app at ${address} is not qBittorrent. Check the address.`, { tone: "warn" });
    case "not_chosen": return line(`The program at ${address} is not one of your chosen apps. Check the address, or choose qBittorrent in Apps.`,
      { tone: "warn", action: taken ? "" : link("apps", "Choose apps") });
    default: return "";
  }
}

// What is typed stays in the field: value is the saved address only.
function addressForm({ address }, ui) {
  const { addressError } = ui.settings;
  return '<form class="field" data-action="save-qbt" novalidate><label for="qbt-address">Address of its web interface</label>' +
    '<div class="line"><input class="input grow" id="qbt-address" type="text" inputmode="url" autocomplete="off" autocapitalize="none" autocorrect="off" spellcheck="false" ' +
    `data-action="qbt-address" data-key="qbt-address" value="${esc(address)}" aria-describedby="${addressError ? "qbt-address-error " : ""}qbt-address-help"${addressError ? ' aria-invalid="true"' : ""}>` +
    `<button type="submit" class="btn" data-key="save-qbt"${off(ui)}>Save</button></div>${fieldError("qbt-address-error", addressError)}` +
    '<p class="help" id="qbt-address-help">127.0.0.1 is your NAS itself. The port is the one you open qBittorrent with.</p></form>';
}

// portCard is "" with a provider that can't forward ports.
export function portCard(state, ui) {
  const pf = state.portForward;
  if (!pf) return "";
  const { on, taken, qbittorrent: qbt } = pf;
  return setCard("port", "Port forwarding",
    `<div class="part">${option(ui, "portForward", "Get a port", "Lets people on the internet reach a chosen app through the VPN, such as a torrent app.", on)}${on ? portSays(state, ui) : ""}</div>` +
    (on ? `<div class="part">${option(ui, "qbittorrent", "Set the port in qBittorrent",
      "App VPN keeps the port up to date in qBittorrent. It also turns off its UPnP port mapping, which is useless behind a VPN.", qbt.on)}` +
      `${qbt.on ? qbtSays(qbt, taken) + addressForm(qbt, ui) : ""}</div>` : ""));
}

// ---------- Actions ----------

// copyPort is for both pages: page is where the button is.
export const copyPort = (page) => async (el, ctx) => {
  const mine = ctx.ui[page], { port } = ctx.state.portForward || {};
  if (port) forAWhile(ctx, mine, "portCopy", { ok: await toClipboard(String(port)) });
};

async function saveAddress(ctx) {
  const mine = ctx.ui.settings, address = control("qbt-address").value.trim();
  if (ctx.ui.busy) return;
  mine.addressError = address ? "" : "Enter the address of qBittorrent.";
  if (address) {
    try {
      await ctx.send("qbittorrent", { on: true, address });
      const field = control("qbt-address"), saved = ctx.state?.portForward?.qbittorrent.address;
      if (field && saved) field.value = saved; // as the server wrote it
    } catch (e) {
      mine.addressError = e.message;
      ctx.refresh(); // without an answer, it may be saved all the same
    }
  }
  ctx.render();
  focusBack(mine.addressError ? "qbt-address" : "save-qbt", ["save-qbt"]);
}

// portActions are those of the card, for the "on" of Settings.
export const portActions = {
  click: {
    portForward(el, ctx) { ctx.change("options", { portForward: !ctx.state.portForward?.on }); },
    qbittorrent(el, ctx) {
      ctx.ui.settings.addressError = "";
      ctx.change("qbittorrent", { on: !ctx.state.portForward?.qbittorrent.on });
    },
    reconnect(el, ctx) { ctx.change("reconnect"); },
    "copy-port": copyPort("settings")
  },
  input: {
    "qbt-address"(el, ctx) {
      if (!ctx.ui.settings.addressError) return;
      ctx.ui.settings.addressError = "";
      ctx.render();
    }
  },
  submit: { "save-qbt"(el, ctx) { saveAddress(ctx); } }
};
