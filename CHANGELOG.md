# Changelog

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
