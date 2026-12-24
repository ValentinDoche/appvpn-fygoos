// The five dialogs of design/dialogs.html, with the words of design/COPY.md.
import assert from "node:assert/strict";
import { test } from "node:test";

import { dialogHTML, killSwitchOffDialog, replaceFile, replaceFileDialog, signOutDialog } from "../../src/appvpn/ui/dialog.js";
import { readState } from "./states.mjs";

const app = (title, change) => ({ name: title, title, running: true, selected: true, ...change });
const withApps = (name, ...apps) => ({ ...readState(name), apps });
const show = (d) => `${d.title} ${d.body.replace(/<[^>]*>/g, " ")} [${d.ok}]`.replace(/\s+/g, " ").replaceAll("&#39;", "'");

test("sign-out counts every chosen app, stopped or to choose again", () => {
  assert.equal(show(signOutDialog(readState("connected"))),
    "Sign out of NordVPN? Your token is deleted from the NAS and 3 apps will use your home connection. [Sign out]");
  assert.match(show(signOutDialog(withApps("connected", app("A", { running: false }), app("B", { selected: false })))), /and 1 app will use/);
  assert.match(show(signOutDialog(withApps("connected", app("A"), app("B", { selected: false, recovered: true })))), /and 2 apps will use/);
  assert.equal(show(signOutDialog(withApps("connected"))), "Sign out of NordVPN? Your token is deleted from the NAS. [Sign out]");
});

test("sign-out names the provider in use, escaped", () => {
  const dialog = signOutDialog({ ...readState("connected"), provider: "surfshark", providerName: "Surf<b>shark" });
  assert.equal(dialog.title, "Sign out of Surf<b>shark?");
  assert.match(dialogHTML(dialog), /Sign out of Surf&lt;b&gt;shark\?/);
});

test("sign-out-file", () => {
  assert.equal(show(signOutDialog(readState("wireguard"))),
    "Remove your WireGuard file? You are signed out, the file is deleted from the NAS and 3 apps will use your home connection. [Sign out]");
  assert.equal(show(signOutDialog(withApps("wireguard"))), "Remove your WireGuard file? You are signed out and the file is deleted from the NAS. [Sign out]");
});

test("sign-out-login", () => {
  assert.equal(show(signOutDialog(readState("signed-in-login"))),
    "Sign out of Private Internet Access? Your username and password are deleted from the NAS and 3 apps will use your home connection. [Sign out]");
  assert.equal(show(signOutDialog(withApps("signed-in-login"))), "Sign out of Private Internet Access? Your username and password are deleted from the NAS. [Sign out]");
});

test("sign-out-key", () => {
  assert.equal(show(signOutDialog(readState("signed-in-key"))),
    "Sign out of Surfshark? Your private key is deleted from the NAS and 3 apps will use your home connection. [Sign out]");
  assert.equal(show(signOutDialog(withApps("signed-in-key"))), "Sign out of Surfshark? Your private key is deleted from the NAS. [Sign out]");
});

test("sign-out of the file of a brand names the brand, and says that the file is deleted", () => {
  assert.equal(show(signOutDialog(readState("signed-in-brand-file"))),
    "Sign out of Proton VPN? You are signed out, the file is deleted from the NAS and 3 apps will use your home connection. [Sign out]");
  assert.match(show(replaceFileDialog(readState("signed-in-brand-file"), [{ name: "new.conf" }])), /^Replace proton-nl\.conf\?/);
});

test("sign-out of a kind this window does not know says nothing of what is deleted", () => {
  const state = { ...readState("connected"), account: { sign: "later" } };
  assert.equal(show(signOutDialog(state)), "Sign out of NordVPN? You are signed out and 3 apps will use your home connection. [Sign out]");
  assert.equal(show(signOutDialog({ ...state, apps: [] })), "Sign out of NordVPN? You are signed out. [Sign out]");
});

test("kill-switch-off lists 3 names at most", () => {
  const five = ["A", "B", "C", "D", "E"].map((t) => app(t));
  assert.equal(show(killSwitchOffDialog(withApps("connected", ...five))),
    "Turn off the kill switch? If the VPN drops, these apps will use your home connection: A, B, C and 2 more [Turn off]");
  assert.match(show(killSwitchOffDialog(withApps("connected", ...five.slice(0, 3)))), /: A, B, C \[/);
  for (const name of ["connected", "blocked"]) {
    assert.equal(show(killSwitchOffDialog(withApps(name))),
      "Turn off the kill switch? If the VPN drops, the apps you choose later will use your home connection. [Turn off]");
  }
});

test("kill-switch-off with one app names it in the sentence", () => {
  assert.match(show(killSwitchOffDialog(withApps("connected", app("A")))), /If the VPN drops, A will use your home connection\./);
});

test("kill-switch-off-while-down counts the apps that run and names them all", () => {
  const off = app("Sonarr", { running: false });
  assert.equal(show(killSwitchOffDialog(withApps("blocked", app("A"), app("B"), off))),
    "Turn off the kill switch? The VPN is down. Turning off the kill switch exposes 2 apps now. A, B, Sonarr will use your home connection until the VPN is back. [Turn off now]");
  assert.match(show(killSwitchOffDialog(withApps("blocked", app("A")))), /exposes 1 app now\./);
  assert.match(show(killSwitchOffDialog(withApps("blocked", off))),
    /The VPN is down, but none of your chosen apps is running\. Sonarr will use your home connection if it starts before the VPN is back\./);
  assert.match(show(killSwitchOffDialog(withApps("blocked", off, { ...off, title: "B" }))), /if they start before/);
  assert.match(show(killSwitchOffDialog(readState("connecting"))), /The VPN is down\./);
});

test("replace-file", () => {
  const state = readState("wireguard");
  assert.equal(show(replaceFileDialog(state, [{ name: "office-nl.conf" }])),
    "Replace office-fr.conf? The VPN reconnects with office-nl.conf and the old file is deleted from the NAS. Your choice of apps stays the same. " +
    "Your apps have no internet access until the VPN is connected. [Replace file]");
  assert.match(show(replaceFileDialog({ ...state, killSwitch: false, account: { provider: "wireguard" } }, [{ name: "x" }])),
    /^Replace your WireGuard file\?.* Your apps may use your home connection until the VPN is connected\./);
});

test("replaceFile reads the file only once confirmed", async () => {
  let run, content;
  const sent = [], ctx = { state: readState("wireguard"), confirm: (c, r) => { [content, run] = [c, r]; return Promise.resolve(true); }, send: async (...a) => { sent.push(a); } };
  await replaceFile(ctx, [new File(["[Interface]"], "new.conf")]);
  assert.match(content(readState("wireguard")).body, /new\.conf/);
  assert.deepEqual(sent, []);
  await run();
  assert.deepEqual(sent, [["signin", { provider: "wireguard", conf: "[Interface]", confName: "new.conf" }]]);
  ctx.state = { ...ctx.state, provider: "openvpn" }; // the provider in use, whatever it is
  await run();
  assert.equal(sent[1][1].provider, "openvpn");
  await replaceFile(ctx, [new File(["x".repeat(32769)], "big.conf")]);
  await assert.rejects(run, /^Error: This file is too large for a WireGuard file\. Choose another one\.$/);
});

test("a dialog with nothing left to confirm closes", () => {
  for (const state of [null, readState("signed-out")]) {
    for (const d of [signOutDialog, killSwitchOffDialog, replaceFileDialog]) assert.equal(d(state, []), null);
  }
  assert.equal(killSwitchOffDialog({ ...readState("connected"), killSwitch: false }), null);
  assert.equal(replaceFileDialog(readState("connected"), [{ name: "x" }]), null);
});

test("names are escaped, and the confirm button shows that it works", () => {
  const evil = "<img src=x>", state = { ...withApps("wireguard", app(evil)), account: { fileName: evil } };
  for (const d of [killSwitchOffDialog(state), replaceFileDialog(state, [{ name: evil }])]) assert.doesNotMatch(dialogHTML(d), /<img/);
  assert.match(dialogHTML(signOutDialog(state), { running: true }), /data-key="dialog-ok" disabled><span class="busy spin" aria-hidden="true"><\/span>Sign out/);
});
