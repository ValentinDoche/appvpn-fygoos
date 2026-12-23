# Changelog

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
