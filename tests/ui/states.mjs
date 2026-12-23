// Sample states of GET api/state: those the Go tests check against the real
// type (src/appvpn/testdata/states), and ours for what they leave out.
import { existsSync, readFileSync, readdirSync } from "node:fs";

const FOLDERS = ["../../src/appvpn/testdata/states/", "./states/"].map((f) => new URL(f, import.meta.url)).filter((f) => existsSync(f));

export const stateNames = [...new Set(FOLDERS.flatMap((f) => readdirSync(f)))].map((f) => f.replace(".json", "")).sort();

export function readState(name) {
  const folder = FOLDERS.find((f) => existsSync(new URL(name + ".json", f)));
  return JSON.parse(readFileSync(new URL(name + ".json", folder), "utf8"));
}
