# appvpn-fygoos

App VPN for FygoOS (fnOS): sends the internet traffic of chosen apps through a VPN. Native, no Docker. Repo https://github.com/ValentinDoche/appvpn-fygoos, branch `main`. Follows the common package base (`../CLAUDE.md`); only this project's values and differences are listed here.

## Conventions

- English everywhere, one commit per feature, no attribution line. LF line endings.
- Go: `main.go` only parses flags and wires things; package `appvpn` does the work, one file per job (`tunnel.go`, `routing.go`, `firewall.go`, `apps.go`, `leaktest.go`, `monitor.go`, `server.go`, `api.go`…) and one file per provider (`provider_<name>.go`, implementing `Provider` in `provider.go`). No global mutable state, sentinel errors wrapped with `%w`, test names are sentences. Standard library only (plus gateway-fygoos).
- Tests: `go test ./...` (portable tests run on Windows), Linux tests with `GOOS=linux go test -c` then run in WSL. `tests/integration.sh` in WSL before tagging.
- CI runs `tests/integration.sh` on x86-64 and on a native ARM64 runner (`ubuntu-24.04-arm`, job `test-arm64` in `release.yml`); both must pass before a release.
- Release through CI only, tag `v<manifest version>`, no previews. CI also installs and upgrades the package on a real FygoOS (`fygoos-test.yml` of openspeedtest-fygoos).
- Release notes: a `## <version>` section on top of `CHANGELOG.md`, published as is; a missing or malformed one stops the release. First line: the upstream version with a link to its release notes. Then `### Features`, `### Fixes`, `### Core` (upstream app update, gateway-fygoos) and `### CI/CD` (only when the build, test or release process changes, not the tests a version went through), in this order, only those with entries. One change per line, short and professional, ending with a link to the commit that makes it: `- Change. ([abc1234](https://github.com/<owner>/<repo>/commit/abc1234))`. List what changed since the last release, never a loose paragraph. `changelog` in the manifest (shown in the App Center): the same Features, Fixes and Core in one line.
- gateway-fygoos is pinned in `src/go.mod`, like a `package.json`. Dependabot opens the pull request that bumps it (minor and patch tags), and nothing is merged, tagged or released by itself. `check-upstream.yml` (every 8 h) opens an issue for a security version (a line `Security: ...` in the tag message: merge the bump, then release a new package revision) and for a major version.
- A release waits for the owner's approval (GitHub environment `release`, required reviewer; `release.yml` stops without one) and its tag must be on `main`. One release at a time: a run waiting for approval holds the next one. The screenshots come back as a branch and an issue, to merge by pull request. A failed release opens an issue.
- Actions are pinned by commit, with the version in a comment, and updated by Dependabot. The workflow and the scripts of openspeedtest-fygoos are pinned by commit too, in two places of `release.yml` (`test-fygoos`, `screenshots`): change both together, after a review.
- Go: the `go` line of `src/go.mod` is a supported release and CI builds with its latest patch. `test.yml` (pull requests, `main`) and the release run `go vet`, the tests and `govulncheck`: a known vulnerability in code we call blocks the release.
- The released `.fpk` has a GitHub build provenance attestation (`gh attestation verify`).

## Manifest

- `appname=appvpn`, `display_name=App VPN`, own versioning `x.y.z-r`, `maintainer=ValentinD`.
- `run-as: root` (tunnel, ip rules, iptables). Refused in the official store for a long-running service; fine for manual install.
- No port, no External access, no Window/New tab choice (unlike the common base): socket only, `cmd/main` passes `-settings /dev/null`, no `wizard/install` nor `wizard/config` (FygoOS 1.2.1010 refuses empty forms). Desktop entry for admins only. `upgrade_callback` removes the `settings` of 0.1.0-1.

## Differences from the common base

- **Changes only from the FygoOS window**: POSTs need the socket (`gateway.FromSocket`), `X-Requested-With: appvpn`, and not `X-Trim-Isadmin: false`.
- **Secrets**: `config.json` in `TRIM_PKGVAR`, mode 0600, folder 0700. No shared folder (a token must not be visible in Files). `wizard/uninstall` asks to keep or delete them (`wizard_delete_data`).
- No upstream binary: `build.sh` compiles `src/` only.

## Network design (validated on nas01, see `../../docs/vpn-fygoos-etude.md`)

- WireGuard `appvpn0` via netlink (no `wg` tool on FygoOS), fwmark `0x5c1` on encrypted packets (they keep the app's socket owner: the kill switch lets that mark out).
- `ip rule uidrange U-U lookup 5180` (prio 5100); table 5180: default dev `appvpn0` + `throw` routes for RFC1918, 100.64/10, 169.254/16.
- DNS: `uidrange … ipproto udp/tcp dport 53 lookup 5181` (prio 5099, tunnel only), DNAT to the provider's DNS, mangle mark `0x5c0` → 5181 if rerouted.
- Chains `APPVPN_MARK`, `APPVPN_DNS`, `APPVPN_NAT`, `APPVPN_KILL`, `APPVPN_ONLY` (tunnel reserved to selected UIDs), `APPVPN_FWD`, `APPVPN_KILL6` (IPv6 block, local prefixes detected at runtime).
- Tailscale uses marks `0x80000/0xff0000` and rules 5210-5270: keep ours distinct and below 5210.
- Apps: `/var/apps/<app>/var` owner = the app's user; root-owned apps are skipped. Select by appname, resolve to UID at each apply and every 30 s.
- Stop (`cmd/main stop`, SIGTERM) removes everything; `appvpn -cleanup` does the same (used if the server had to be killed, and on uninstall). Checked on nas01 (0.1.0-2): uninstalling while connected left the apps working without the VPN.

## Providers

- NordVPN: token → `/v1/users/services/credentials` (NordLynx key); servers only from `/v1/servers/recommendations` (`filters[country_id]` or `filters[country_city_id]`, ids from `/v1/servers/countries`), first online one in NordVPN's order. Never the least loaded of `/v1/servers`: idle servers (load 0) never answer the handshake (seen on nas01). Address `10.5.0.2/32`, DNS `103.86.96.100`. No port forwarding.
- WireGuard file: `[Interface]` PrivateKey, Address (IPv4), DNS; one `[Peer]` with PublicKey, PresharedKey, Endpoint. AllowedIPs ignored.
- UI lists ProtonVPN, Surfshark, ExpressVPN, PIA, IPVanish, CyberGhost, OpenVPN file as "Coming soon".

## Known limits

- Port forwarding not implemented. OpenVPN not implemented.
- Docker apps (`config/resource` with `docker-project`, e.g. Home Assistant) are listed as "Docker, not supported": their traffic goes through Docker, not their package user. V2: route their Docker network through the tunnel.
- Leak test uses `api.nordvpn.com/v1/helpers/ips/insights` for the public IP.
- Network rules can't be tested in CI (root): test on nas01 with the torrent IP-leak magnet.

## README images

Every image in `docs/screenshots/` is taken on FygoOS and renewed by each release (`hero` is the app window on `background.png`, the bare FygoOS desktop); a missing one blocks the release.
