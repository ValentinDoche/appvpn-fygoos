// Sample states of GET api/state: those the Go tests check against the real
// type (src/appvpn/testdata/states), and ours for what they leave out.
import { existsSync, readFileSync, readdirSync } from "node:fs";

const FOLDERS = ["../../src/appvpn/testdata/states/", "./states/"].map((f) => new URL(f, import.meta.url)).filter((f) => existsSync(f));

// The forwarded port in all its states, and qBittorrent in all of its own: the
// login sample with this portForward.
const ADDRESS = "127.0.0.1:8080", PORT = { on: true, state: "active", port: 47047 }, APP = { app: "qBittorrent" };
const forward = (change, qbittorrent = { on: false, state: "off" }) => ({ on: true, ...change, qbittorrent: { address: ADDRESS, ...qbittorrent } });
const qbt = (state, change = {}) => forward({ ...PORT, ...change }, { on: true, state });
const DOWN = { state: "connecting", reconnecting: false, attempt: 1, server: "paris402", country: "France" };
const PORTS = {
  "pf-off": { portForward: forward({ on: false, state: "off" }) },
  "pf-waiting": { portForward: forward({ state: "waiting" }, { on: true, state: "waiting" }), protection: "connecting", status: DOWN },
  "pf-asking": { portForward: forward({ state: "asking" }) },
  "pf-active": { portForward: forward(PORT) },
  "pf-used": { portForward: forward({ ...PORT, ...APP }) },
  "pf-taken": { portForward: forward({ ...PORT, taken: true }) },
  "pf-unavailable": { portForward: forward({ state: "unavailable" }), country: "US" },
  "pf-unavailable-any": { portForward: forward({ state: "unavailable" }), country: "" },
  "pf-failed": { portForward: forward({ state: "failed", code: "port_refused", error: "Private Internet Access refused to give a port. App VPN keeps trying." }) },
  "pf-qbt-setting": { portForward: qbt("setting") },
  "pf-qbt-set": { portForward: qbt("set", APP) },
  "pf-qbt-set-only": { portForward: qbt("set") },
  "pf-qbt-no-answer": { portForward: qbt("no_answer") },
  "pf-qbt-login": { portForward: qbt("login_needed") },
  "pf-qbt-other": { portForward: qbt("not_qbittorrent") },
  "pf-qbt-not-chosen": { portForward: qbt("not_chosen", { taken: true }) }
};

export const stateNames = [...new Set([...FOLDERS.flatMap((f) => readdirSync(f)).map((f) => f.replace(".json", "")), ...Object.keys(PORTS)])].sort();

export function readState(name) {
  if (Object.hasOwn(PORTS, name)) return { ...readState("signed-in-login"), ...structuredClone(PORTS[name]) };
  const folder = FOLDERS.find((f) => existsSync(new URL(name + ".json", f)));
  return JSON.parse(readFileSync(new URL(name + ".json", folder), "utf8"));
}
