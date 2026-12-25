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

// What a real NAS may have and the other samples do not: many apps, and with
// longCountries many countries ("many"), then names as long as they can be.
const TITLES = ["Prowlarr", "qBittorrent", "Sonarr", "Radarr", "Lidarr", "Readarr", "Bazarr", "Jellyfin", "Jellyseerr", "Transmission", "SABnzbd", "NZBGet", "Syncthing",
  "Tautulli", "FlareSolverr", "Navidrome", "Audiobookshelf", "Kavita", "FreshRSS", "Paperless-ngx Document Management System", "Home Assistant", "Immich"];
const manyApps = (titles) => titles.map((title, i) => {
  const docker = i > 19, selected = i < 9, running = i % 5 !== 2;
  return { name: "app-" + i, title, user: "app-" + i, running, docker, selected, protection: docker ? "unsupported" : !selected ? "off" : running ? "protected" : "stopped" };
});
const LONG_APP = "Averylongapplicationnamewithoutanyspacetobreakatsixtyletters", LONG_CITY = "Saint-Germain-en-Laye-Notre-Dame-des-Champs-et-Montmorency sur Seine (virtual location)";
const LONG_FILE = "office-network-of-the-whole-company-frankfurt-am-main-0042-tcp.ovpn", LONG_NAME = "a-very-long-username-of-a-manual-setup@mail.example-company.com";
const longNames = (state) => ({ ...state, apps: manyApps([LONG_APP, ...TITLES.slice(1)]),
  leak: { ...state.leak, app: LONG_APP }, status: { ...state.status, server: "a-very-long-server-name-0042.frankfurt.region.vpn.example.com" } });
const BIG = {
  many: () => ({ ...readState("leak-passed"), apps: manyApps(TITLES) }),
  "long-names": () => {
    const state = longNames(readState("leak-passed"));
    return { ...state, city: LONG_CITY, status: { ...state.status, city: LONG_CITY } };
  },
  "long-file": () => {
    const state = longNames(readState("signed-in-openvpn-login"));
    return { ...state, account: { ...state.account, fileName: LONG_FILE, username: LONG_NAME } };
  }
};

// longCountries is the list for these states: 90 countries, one with many cities.
export function longCountries() {
  const names = new Intl.DisplayNames("en", { type: "region" });
  const codes = ("AD AE AL AM AR AT AU AZ BA BD BE BG BO BR BS BT BY BZ CA CH CL CO CR CY CZ DE DK DO DZ EC EE EG ES FI FR GB GE GH GR GT HK HN HR HU ID IE IL IM IN IS IT JE JM JP KE KH KR KY KZ " +
    "LA LB LI LK LT LU LV MA MC MD ME MK MM MN MT MX MY NG NL NO NP NZ PA PE PH PK PL PT RO RS US").split(" ");
  const cities = ["Paris", "Marseille", LONG_CITY, "Bordeaux", "Lille", "Lyon", "Nantes", "Nice", "Rennes", "Strasbourg", "Toulouse"];
  return codes.map((code) => ({ code, name: names.of(code), servers: 40, cities: (code === "FR" ? cities : ["Capital"]).map((name) => ({ name, servers: 20 })) }));
}

export const stateNames = [...new Set([...FOLDERS.flatMap((f) => readdirSync(f)).map((f) => f.replace(".json", "")), ...Object.keys(PORTS), ...Object.keys(BIG)])].sort();

export function readState(name) {
  if (Object.hasOwn(BIG, name)) return BIG[name]();
  if (Object.hasOwn(PORTS, name)) return { ...readState("signed-in-login"), ...structuredClone(PORTS[name]) };
  const folder = FOLDERS.find((f) => existsSync(new URL(name + ".json", f)));
  return JSON.parse(readFileSync(new URL(name + ".json", folder), "utf8"));
}
