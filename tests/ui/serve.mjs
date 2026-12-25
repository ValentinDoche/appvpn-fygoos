// The window with made-up states, without a NAS: node tests/ui/serve.mjs, then
// http://127.0.0.1:8180/app/appvpn/. Pick the state with /state/<name>: see
// states.mjs ("many" and "long-names" also have 90 countries), "down" (no answer), "slow" (12 s) or "forbidden" (not an admin).
// Changes are accepted and do nothing; /fail/<code> makes them fail, /fail/ not.
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { longCountries, readState } from "./states.mjs";

const PREFIX = "/app/appvpn/";
const UI = new URL("../../src/appvpn/ui/", import.meta.url);
const TYPES = { html: "text/html; charset=utf-8", js: "text/javascript; charset=utf-8", css: "text/css; charset=utf-8", svg: "image/svg+xml" };
// As in server.go.
const CSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
  "connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'none'; frame-ancestors 'self'";
const COUNTRIES = [["FR", "France", ["Paris", "Marseille"]], ["DE", "Germany", ["Berlin", "Frankfurt"]], ["JP", "Japan", ["Tokyo"]]]
  .map(([code, name, cities]) => ({ code, name, servers: 40, cities: cities.map((c) => ({ name: c, servers: 20 })) }));

// As the lists of Private Internet Access and Surfshark: no count, and a mark in the name of a virtual location.
const UNCOUNTED = [["DZ", "Algeria (virtual)", []], ["FR", "France", ["Paris"]], ["US", "United States", ["Alabama (virtual)", "Chicago"]]]
  .map(([code, name, cities]) => ({ code, name, servers: 0, ...code === "US" && { noPort: true }, cities: cities.map((c) => ({ name: c, servers: 0, ...code === "US" && { noPort: true } })) }));

let current = "connected", fail = "";
const wait = (ms) => new Promise((done) => setTimeout(done, ms));

createServer(async (req, res) => {
  const { pathname } = new URL(req.url, "http://localhost");
  const send = (code, body, type = "application/json") => {
    res.writeHead(code, { "Content-Type": type, "Cache-Control": "no-cache", "Content-Security-Policy": CSP, "X-Content-Type-Options": "nosniff" });
    res.end(typeof body === "string" || body instanceof Uint8Array ? body : JSON.stringify(body));
  };
  const pick = pathname.match(/^\/(state|fail)\/([\w-]*)$/);
  if (pick) {
    if (pick[1] === "state") current = pick[2]; else fail = pick[2];
    return send(200, { current, fail });
  }
  if (!pathname.startsWith(PREFIX)) return send(404, "Not found", "text/plain");
  const path = pathname.slice(PREFIX.length) || "index.html";
  try {
    if (!path.startsWith("api/")) return send(200, await readFile(new URL(path, UI)), TYPES[path.split(".").pop()] || "text/plain");
    if (current === "down") return req.socket.destroy();
    if (current === "forbidden") return send(403, { error: "Open App VPN from the FygoOS desktop, as an admin.", code: "not_admin" });
    if (current === "slow") await wait(12000);
    if (path === "api/countries" && ["many", "long-names"].includes(current)) return send(200, longCountries());
      if (path === "api/countries") return send(200, ["pia", "surfshark"].includes(readState(current).provider) ? UNCOUNTED : COUNTRIES);
    if (req.method === "POST") {
      await wait(400);
      if (fail) return send(400, { error: "The change failed (" + fail + ").", code: fail });
      if (path === "api/diagnostics") return send(200, "App VPN 0.4.0-1\n", "text/plain");
    }
    return send(200, readState(current === "slow" ? "connected" : current));
  } catch {
    return send(404, { error: "Not found: " + path });
  }
}).listen(Number(process.env.PORT) || 8180, "127.0.0.1", () => console.log("http://127.0.0.1:" + (process.env.PORT || 8180) + PREFIX));
