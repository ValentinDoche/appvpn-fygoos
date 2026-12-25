# Changelog

## Unreleased

### Core

- gateway-fygoos 1.4.1. Nothing changes in App VPN: the new parts (a waiting page that reloads by itself, an option to hide the prefix) are for apps served through the gateway. ([8d921c6](https://github.com/ValentinDoche/appvpn-fygoos/commit/8d921c6))

## 0.8.0-1

Window version: App VPN fits a phone, a tablet and full screen.

### Features

- The window fits a phone, a tablet and a small window: one column, a page that scrolls, and a navigation bar at the bottom on a phone and an upright tablet. ([97d9ebb](https://github.com/ValentinDoche/appvpn-fygoos/commit/97d9ebb)) ([d8ebf1c](https://github.com/ValentinDoche/appvpn-fygoos/commit/d8ebf1c))
- Touch: on a narrow screen, buttons and lists are at least 44 px high, and what was only in a tooltip is written on the page. ([f4db6c3](https://github.com/ValentinDoche/appvpn-fygoos/commit/f4db6c3))
- Large window and full screen: the content grows with the window, up to 1600 px wide, and stays centred. The default window does not change. ([06c55a7](https://github.com/ValentinDoche/appvpn-fygoos/commit/06c55a7))
- In the FygoOS mobile app, changing page does not reload the window. It adds no step to the history either. ([c1085d9](https://github.com/ValentinDoche/appvpn-fygoos/commit/c1085d9)) ([8744406](https://github.com/ValentinDoche/appvpn-fygoos/commit/8744406))

### Fixes

- NordVPN: a slow answer of its servers to one request no longer makes the others wait, and an answer that is too large or sends to another address is refused. ([54c0c3f](https://github.com/ValentinDoche/appvpn-fygoos/commit/54c0c3f))
- NordVPN: its requests no longer use the proxy set on the NAS, if any, as for the other providers. ([54c0c3f](https://github.com/ValentinDoche/appvpn-fygoos/commit/54c0c3f))
- While a network command of the NAS is slow, the window still shows the last known state for a few seconds. If it lasts, the window says as before that the status is unknown. ([796b736](https://github.com/ValentinDoche/appvpn-fygoos/commit/796b736)) ([bdab986](https://github.com/ValentinDoche/appvpn-fygoos/commit/bdab986))
- With the dark theme, the window no longer opens with a light flash, and it appears sooner. ([448b4bb](https://github.com/ValentinDoche/appvpn-fygoos/commit/448b4bb))

### CI/CD

- Each pull request is also checked with the race detector of Go and with staticcheck. ([bbf5122](https://github.com/ValentinDoche/appvpn-fygoos/commit/bbf5122))

## 0.7.0-1

Start version: with the kill switch on, the chosen apps are blocked from the start of the NAS.

### Features

- Kill switch: the chosen apps are blocked from the start of the NAS, before the network is up, and no longer only once App VPN has started. ([35cf485](https://github.com/ValentinDoche/appvpn-fygoos/commit/35cf485)) ([afdcc8c](https://github.com/ValentinDoche/appvpn-fygoos/commit/afdcc8c))
- **Change to know**: with the kill switch on, a NAS that restarts while App VPN is stopped now keeps the chosen apps blocked until App VPN starts. Before, they got their normal connection back. To give it back to them, start App VPN and turn off the kill switch or the app, or uninstall App VPN. ([35cf485](https://github.com/ValentinDoche/appvpn-fygoos/commit/35cf485))

### Fixes

- When the saved settings are lost or damaged, the apps that used the VPN stay blocked, even if the NAS restarts, until you sign in and choose your apps again. ([35cf485](https://github.com/ValentinDoche/appvpn-fygoos/commit/35cf485)) ([82d183e](https://github.com/ValentinDoche/appvpn-fygoos/commit/82d183e))

### Core

- App VPN installs a small system service, `appvpn-boot`, and its folder `/var/lib/appvpn`. Uninstalling App VPN removes both. ([afdcc8c](https://github.com/ValentinDoche/appvpn-fygoos/commit/afdcc8c)) ([6d7fdb0](https://github.com/ValentinDoche/appvpn-fygoos/commit/6d7fdb0))

### CI/CD

- The GitHub Actions of the build, the tests and the release are updated, still pinned by commit. ([105fa95](https://github.com/ValentinDoche/appvpn-fygoos/commit/105fa95))

## 0.6.0-1

Provider version: Private Internet Access, Surfshark, Proton VPN, IPVanish, ExpressVPN, CyberGhost and any OpenVPN file can be used.

### Features

- Private Internet Access: sign in with your username and password, over WireGuard. Both are saved on the NAS, to connect again by itself. ([610c85c](https://github.com/ValentinDoche/appvpn-fygoos/commit/610c85c)) ([f425a34](https://github.com/ValentinDoche/appvpn-fygoos/commit/f425a34))
- Private Internet Access: choose a country or a city. The virtual locations say so, and the recommended server is a real one when there is one. ([610c85c](https://github.com/ValentinDoche/appvpn-fygoos/commit/610c85c))
- Private Internet Access: a server that gives an address of your home network, or your NAS as DNS, is not used. ([78dd42f](https://github.com/ValentinDoche/appvpn-fygoos/commit/78dd42f))
- Private Internet Access: port forwarding, off by default. The port stays the same from server to server, is open only while an app you chose listens on it, and "Any country" then uses the servers that forward one. ([e2590d2](https://github.com/ValentinDoche/appvpn-fygoos/commit/e2590d2)) ([40a0750](https://github.com/ValentinDoche/appvpn-fygoos/commit/40a0750))
- qBittorrent: App VPN can set the forwarded port in it and turn off its UPnP, without any password. ([2bc9fd4](https://github.com/ValentinDoche/appvpn-fygoos/commit/2bc9fd4)) ([40a0750](https://github.com/ValentinDoche/appvpn-fygoos/commit/40a0750))
- Settings: "Signed in as" with your username, and "Update password" without signing out. ([f425a34](https://github.com/ValentinDoche/appvpn-fygoos/commit/f425a34))
- Surfshark: sign in with a WireGuard private key of your Surfshark account, then choose a country or a city. The key is saved on the NAS and never sent, and the virtual locations say so. ([70a9eaf](https://github.com/ValentinDoche/appvpn-fygoos/commit/70a9eaf))
- ExpressVPN, CyberGhost and any other provider: sign in with an OpenVPN file, and its username and password when it needs them. The file or the password can be replaced alone. ([252e273](https://github.com/ValentinDoche/appvpn-fygoos/commit/252e273))
- OpenVPN file: its certificates and key can be files of their own, chosen with it. ([252e273](https://github.com/ValentinDoche/appvpn-fygoos/commit/252e273))
- OpenVPN: the client runs as a user without any right, and App VPN alone changes the network. The kill switch and the leak protections are the same as with WireGuard. ([5022b01](https://github.com/ValentinDoche/appvpn-fygoos/commit/5022b01))
- Proton VPN and IPVanish: sign in with the WireGuard file of your account. ([70a9eaf](https://github.com/ValentinDoche/appvpn-fygoos/commit/70a9eaf))
- Provider logos: in the colours of their brands, with the one of CyberGhost instead of its letters. ([937ad44](https://github.com/ValentinDoche/appvpn-fygoos/commit/937ad44))
- Sign-in: a ZIP file, or a file of another kind than the one expected, is refused with a sentence that says what to choose. ([0657229](https://github.com/ValentinDoche/appvpn-fygoos/commit/0657229))
- Sign-in: the first page says that a WireGuard or OpenVPN file works with any other provider. ([0657229](https://github.com/ValentinDoche/appvpn-fygoos/commit/0657229))
- Sign-in: screen readers say how many files are chosen, and their names. ([0657229](https://github.com/ValentinDoche/appvpn-fygoos/commit/0657229))

### Fixes

- Sign-in: in a short window, the form scrolls from its top. ([f425a34](https://github.com/ValentinDoche/appvpn-fygoos/commit/f425a34))
- Overview: in a narrow window, the text of the banner stays readable, with its button under it. ([4ed77c4](https://github.com/ValentinDoche/appvpn-fygoos/commit/4ed77c4))
- WireGuard file: an empty `PresharedKey` line is read as no preshared key, instead of refusing the file. ([70a9eaf](https://github.com/ValentinDoche/appvpn-fygoos/commit/70a9eaf))

### Core

- The log says when a sign-out has removed the network rules, and when App VPN starts signed out. ([8f07d70](https://github.com/ValentinDoche/appvpn-fygoos/commit/8f07d70))
- The package contains the OpenVPN client 2.6.24, with OpenSSL 3.5.10, built from source for ARM64 and x86-64. The license texts are in the package and the sources are attached to the release. ([e11be5c](https://github.com/ValentinDoche/appvpn-fygoos/commit/e11be5c))

### CI/CD

- The OpenVPN client is built from pinned archives, must match its expected checksum and is run on both architectures. ([e11be5c](https://github.com/ValentinDoche/appvpn-fygoos/commit/e11be5c))
- The network tests also run with a real OpenVPN server, on both architectures, and the reader of OpenVPN files is fuzzed. ([5503ca5](https://github.com/ValentinDoche/appvpn-fygoos/commit/5503ca5))
- An issue is opened for each new version of OpenVPN, OpenSSL, libcap-ng and Zig. ([b36a7ca](https://github.com/ValentinDoche/appvpn-fygoos/commit/b36a7ca))

## 0.5.0-1

Providers version: the sign-in is ready for more VPN providers, and the kill switch covers the end of the connections too.

### Features

- Sign-in: square tiles with the logo and the name of each provider. ([13bda16](https://github.com/ValentinDoche/appvpn-fygoos/commit/13bda16))
- Proton VPN, Surfshark and Private Internet Access are shown as "Soon": they can't be used yet. ([74829d3](https://github.com/ValentinDoche/appvpn-fygoos/commit/74829d3))
- The logo and the name of your provider are shown in Settings, Location and the dialogs. ([bba6bf0](https://github.com/ValentinDoche/appvpn-fygoos/commit/bba6bf0))

### Fixes

- When a connection made through the VPN is closed, its last packets leave through the VPN only. ([b321821](https://github.com/ValentinDoche/appvpn-fygoos/commit/b321821)) ([b1be731](https://github.com/ValentinDoche/appvpn-fygoos/commit/b1be731))
- With the kill switch on, the IPv6 block also applies to connections opened before it was turned on. ([fccee23](https://github.com/ValentinDoche/appvpn-fygoos/commit/fccee23)) ([97cc754](https://github.com/ValentinDoche/appvpn-fygoos/commit/97cc754))
- With the kill switch on, DNS over TLS (port 853) to the local network is also refused by the routing, as a second barrier. ([fccee23](https://github.com/ValentinDoche/appvpn-fygoos/commit/fccee23))
- A WireGuard file with a second `[Peer]` section, or with a server address that can't be one, is refused. ([80986af](https://github.com/ValentinDoche/appvpn-fygoos/commit/80986af))
- The errors of a WireGuard file have a fixed reason in the log, which never quotes the file. ([8db035f](https://github.com/ValentinDoche/appvpn-fygoos/commit/8db035f))
- A failed or incomplete answer of the system about WireGuard is no longer taken for a success. ([6625311](https://github.com/ValentinDoche/appvpn-fygoos/commit/6625311)) ([8409580](https://github.com/ValentinDoche/appvpn-fygoos/commit/8409580))
- The diagnostics can be downloaded even when a server name has invalid characters. ([d3a36d2](https://github.com/ValentinDoche/appvpn-fygoos/commit/d3a36d2))
- Error messages name the provider in use, or the one that was asked. ([6ea89e8](https://github.com/ValentinDoche/appvpn-fygoos/commit/6ea89e8)) ([fe11a60](https://github.com/ValentinDoche/appvpn-fygoos/commit/fe11a60))
- Settings: the provider and its token are no longer cut in a narrow window. ([f3dc3f7](https://github.com/ValentinDoche/appvpn-fygoos/commit/f3dc3f7))
- After a sign-out from another window, the sign-in starts again at the choice of the provider. ([227d684](https://github.com/ValentinDoche/appvpn-fygoos/commit/227d684))
- Location: the countries of one provider are not kept for another. ([9573ad5](https://github.com/ValentinDoche/appvpn-fygoos/commit/9573ad5))
- Settings saved by a newer version with a provider that this one does not know: the window says so, nothing is retried, and the kill switch keeps the apps blocked. ([7d7b39b](https://github.com/ValentinDoche/appvpn-fygoos/commit/7d7b39b))
- The sign-in says when the list of providers is missing, with a button to try again. ([b14dbb3](https://github.com/ValentinDoche/appvpn-fygoos/commit/b14dbb3))

### Core

- One list of the providers, in the server, which sends it to the window. ([74829d3](https://github.com/ValentinDoche/appvpn-fygoos/commit/74829d3))
- The credentials are saved and erased in one place, and all of them are hidden in the diagnostics. ([b520403](https://github.com/ValentinDoche/appvpn-fygoos/commit/b520403))

### CI/CD

- The network tests run as root on x86-64 and ARM64, on each pull request and before a release; a skipped test is a failure. ([ac750f9](https://github.com/ValentinDoche/appvpn-fygoos/commit/ac750f9)) ([2378970](https://github.com/ValentinDoche/appvpn-fygoos/commit/2378970))
- The parser of WireGuard files is fuzzed on each pull request. ([351b843](https://github.com/ValentinDoche/appvpn-fygoos/commit/351b843)) ([6b5a6d5](https://github.com/ValentinDoche/appvpn-fygoos/commit/6b5a6d5))

## 0.4.0-2

Dependency version: nothing changes in the app.

### Core

- gateway-fygoos 1.2.1: security version, refuses GET and HEAD requests with a body in the apps it proxies, a part App VPN does not use. ([4218188](https://github.com/ValentinDoche/appvpn-fygoos/commit/4218188))

## 0.4.0-1

Interface version: the window is redone from the mockups of `design/`.

### Features

- New window: a status banner on every page, a Settings page, two sign-in choices (NordVPN, WireGuard file), light and dark. ([8dfa2b2](https://github.com/ValentinDoche/appvpn-fygoos/commit/8dfa2b2))
- One word says what the chosen apps can do: Protected, Apps blocked, Apps exposed or Status unknown, with an icon, for the whole and for each app. ([21bd695](https://github.com/ValentinDoche/appvpn-fygoos/commit/21bd695))
- Settings: update the token, replace the WireGuard file, sign out, kill switch, IPv6, diagnostics and version. ([f58a51b](https://github.com/ValentinDoche/appvpn-fygoos/commit/f58a51b))
- Turning the kill switch off, signing out and replacing a file ask first, and say how many apps lose their protection. ([32852bf](https://github.com/ValentinDoche/appvpn-fygoos/commit/32852bf))
- Location: Any country, the current place, a search with its result count, and a card for a WireGuard file. ([dfc90ca](https://github.com/ValentinDoche/appvpn-fygoos/commit/dfc90ca))
- Every error says what happened and what to do; a WireGuard file says why it can't be used. ([e911f83](https://github.com/ValentinDoche/appvpn-fygoos/commit/e911f83))
- Contrast of texts, buttons and edges reworked, AA in both themes. ([c8f023b](https://github.com/ValentinDoche/appvpn-fygoos/commit/c8f023b))
- The diagnostics give the age of the last handshake. ([97ad728](https://github.com/ValentinDoche/appvpn-fygoos/commit/97ad728))

### Fixes

- The window stops showing Protected when App VPN no longer answers, sends something else than a state, or after 10 s without an answer. ([5caaedb](https://github.com/ValentinDoche/appvpn-fygoos/commit/5caaedb))
- A tunnel or routes lost while a reconnection waits for the provider are told within 2 s, instead of Protected for up to 90 s. ([f1694c4](https://github.com/ValentinDoche/appvpn-fygoos/commit/f1694c4))
- A leak test keeps no verdict once its tunnel is gone or the rules failed, and a blocked app is no longer a pass. ([a6d8767](https://github.com/ValentinDoche/appvpn-fygoos/commit/a6d8767))
- Only the leak tests made while connected are remembered. ([bf7d2b4](https://github.com/ValentinDoche/appvpn-fygoos/commit/bf7d2b4))
- A list of countries that failed to load is asked again only on click. ([dfc90ca](https://github.com/ValentinDoche/appvpn-fygoos/commit/dfc90ca))
- A typed token never goes through the HTML of the page and is erased on Back, Cancel and success. ([b461f05](https://github.com/ValentinDoche/appvpn-fygoos/commit/b461f05))
- Keyboard: the focus and the scroll position survive the refresh, dialogs give the focus back. ([8dfa2b2](https://github.com/ValentinDoche/appvpn-fygoos/commit/8dfa2b2))

### Core

- The window is made of ES modules, with tests of every state of the mockups. ([916612f](https://github.com/ValentinDoche/appvpn-fygoos/commit/916612f)) ([c91203d](https://github.com/ValentinDoche/appvpn-fygoos/commit/c91203d))
- Every text of the window is in `design/COPY.md`; a test checks the sentences of the server against it. ([abadf6e](https://github.com/ValentinDoche/appvpn-fygoos/commit/abadf6e))

## 0.3.0-2

Reliability version.

### Features

- The state is Connected only once the VPN server has answered, and the apps are sent to the tunnel only then. ([2ca85d3](https://github.com/ValentinDoche/appvpn-fygoos/commit/2ca85d3))
- When a server does not answer, the next ones are tried; retries slow down, up to 5 minutes. ([844e97d](https://github.com/ValentinDoche/appvpn-fygoos/commit/844e97d))
- The window shows the server being tried, the attempt and the time before the next try. ([63be30e](https://github.com/ValentinDoche/appvpn-fygoos/commit/63be30e))
- The leak test checks which DNS resolver was really used. ([86bb7b3](https://github.com/ValentinDoche/appvpn-fygoos/commit/86bb7b3))
- Diagnostics can be downloaded from the window, without keys or public addresses. ([9ab3b73](https://github.com/ValentinDoche/appvpn-fygoos/commit/9ab3b73))
- The log is rotated at 1 MB, three files kept, readable by root only. ([3cd7ec6](https://github.com/ValentinDoche/appvpn-fygoos/commit/3cd7ec6))

### Fixes

- A tunnel whose routes or interface were lost is repaired, instead of staying Connected with the apps blocked. ([bc3661d](https://github.com/ValentinDoche/appvpn-fygoos/commit/bc3661d))
- A city with a single server is tried again after a failure. ([5f52f03](https://github.com/ValentinDoche/appvpn-fygoos/commit/5f52f03))
- Reconnecting or changing location keeps the working connection when the provider cannot be reached. ([57b851b](https://github.com/ValentinDoche/appvpn-fygoos/commit/57b851b))
- Refused credentials, a rate limit and an unreachable provider are told apart. ([8a05ac3](https://github.com/ValentinDoche/appvpn-fygoos/commit/8a05ac3))
- WireGuard files keep their own DNS in the rules while the VPN reconnects. ([77d17c9](https://github.com/ValentinDoche/appvpn-fygoos/commit/77d17c9))
- The leak test says No leak only for an address of the VPN with IPv6 closed, and never shows an unproven resolver. ([e5d438e](https://github.com/ValentinDoche/appvpn-fygoos/commit/e5d438e))
- Settings written by a newer version no longer open the rules. ([17dfe6c](https://github.com/ValentinDoche/appvpn-fygoos/commit/17dfe6c))
- The log files are never changed through a link. ([6448d3a](https://github.com/ValentinDoche/appvpn-fygoos/commit/6448d3a))
- The apps stay blocked while App VPN is updated: FygoOS runs the uninstall script of the old version, which removed the rules. ([396afe4](https://github.com/ValentinDoche/appvpn-fygoos/commit/396afe4))

## 0.2.0-1

Security version. Updating from 0.1.0-8 opens the apps once, until the new version has started.

### Features

- The kill switch keeps the apps blocked while App VPN is stopped, updated or crashed. ([746a75c](https://github.com/ValentinDoche/appvpn-fygoos/commit/746a75c))
- The window says when the protection rules failed, when App VPN does not answer and when access is refused. ([46765e8](https://github.com/ValentinDoche/appvpn-fygoos/commit/46765e8))
- WireGuard files: MTU, repeated Address and DNS lines and files saved with a BOM are read. ([8e9838e](https://github.com/ValentinDoche/appvpn-fygoos/commit/8e9838e))

### Fixes

- The API answers only the FygoOS desktop, to an admin, reads included. ([9790fc8](https://github.com/ValentinDoche/appvpn-fygoos/commit/9790fc8))
- The firewall rules are replaced in one transaction: no gap when the VPN reconnects. ([9dc2988](https://github.com/ValentinDoche/appvpn-fygoos/commit/9dc2988))
- The apps are blocked before every connection, and lost rules are put back. ([f599fd8](https://github.com/ValentinDoche/appvpn-fygoos/commit/f599fd8))
- Connections coming in from the VPN are dropped. ([4bb7383](https://github.com/ValentinDoche/appvpn-fygoos/commit/4bb7383))
- The apps' DNS cannot leave outside the VPN, local resolvers included. ([0de84af](https://github.com/ValentinDoche/appvpn-fygoos/commit/0de84af))
- IPv6 is blocked whenever the kill switch is on, by routing too. ([62ab736](https://github.com/ValentinDoche/appvpn-fygoos/commit/62ab736))
- An app being updated keeps its rules. ([1234d00](https://github.com/ValentinDoche/appvpn-fygoos/commit/1234d00))
- Damaged settings no longer open the rules. ([ab0ac90](https://github.com/ValentinDoche/appvpn-fygoos/commit/ab0ac90))
- A WireGuard address can no longer take the NAS off its network. ([8e9838e](https://github.com/ValentinDoche/appvpn-fygoos/commit/8e9838e))
- The leak test counts IPv6 with the kill switch and gives no verdict without the home address. ([cd9d10b](https://github.com/ValentinDoche/appvpn-fygoos/commit/cd9d10b))
- Uninstall removes every rule and deletes the data behind a symlink. ([35b0979](https://github.com/ValentinDoche/appvpn-fygoos/commit/35b0979))

### Core

- gateway-fygoos 1.2.0: UID of the process connected to the socket. ([dd92160](https://github.com/ValentinDoche/appvpn-fygoos/commit/dd92160))

### CI/CD

- Actions and shared workflows pinned by commit, Dependabot. ([d28ad2c](https://github.com/ValentinDoche/appvpn-fygoos/commit/d28ad2c))
- gateway-fygoos bumps by pull request, releases approved by the owner. ([235e656](https://github.com/ValentinDoche/appvpn-fygoos/commit/235e656))
- Build provenance attestation of the released package. ([c62625b](https://github.com/ValentinDoche/appvpn-fygoos/commit/c62625b))
- Go 1.27, govulncheck before a merge and a release. ([b66906a](https://github.com/ValentinDoche/appvpn-fygoos/commit/b66906a))
- The network rules are tested on a kernel, in a network namespace. ([ac84493](https://github.com/ValentinDoche/appvpn-fygoos/commit/ac84493))

## 0.1.0-8

First release. The automatic tests do not cover the VPN routing itself.

### Features

- Per-app VPN with a kill switch and IPv6 blocking. ([7a77277](https://github.com/ValentinDoche/appvpn-fygoos/commit/7a77277))
- NordVPN access tokens and WireGuard `.conf` files. ([96f830d](https://github.com/ValentinDoche/appvpn-fygoos/commit/96f830d))
- Leak test of the IP, DNS and IPv6 used by an app. ([c28ff73](https://github.com/ValentinDoche/appvpn-fygoos/commit/c28ff73))
- The VPN sign-in and settings can be kept or deleted at uninstall. ([fa9403f](https://github.com/ValentinDoche/appvpn-fygoos/commit/fa9403f))
