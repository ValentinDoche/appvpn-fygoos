<div align="center">

<img src="package/ICON_256.PNG" width="96" alt="App VPN icon">

# App VPN for FygoOS

Send the internet traffic of the apps you choose, such as qBittorrent or Prowlarr, through a VPN. The rest of the NAS keeps its normal connection.

[![Release](https://img.shields.io/github/v/release/ValentinDoche/appvpn-fygoos?label=release)](../../releases/latest)
[![Support me on Ko-fi](https://img.shields.io/badge/Ko--fi-Support_me-2EA44F?logo=kofi&logoColor=white)](https://ko-fi.com/valentindoche/donate)

<img src="docs/screenshots/hero-0.8.0-1.png" width="860" alt="App VPN running in a FygoOS window">

</div>

## Features

- **Per-app VPN**: pick the apps in a list; only their traffic goes through the tunnel. Local access (FygoOS window, other apps, your home network, Tailscale) keeps working.
- **Providers**: NordVPN (access token, NordLynx), Private Internet Access (username and password, WireGuard), Surfshark (WireGuard private key), Proton VPN and IPVanish (their WireGuard file), ExpressVPN and CyberGhost (their OpenVPN file, with its username and password), and any other WireGuard `.conf` or OpenVPN `.ovpn` file.
- **Location**: country and city, or the server the provider recommends (NordVPN) or that answers first (Private Internet Access and Surfshark, whose virtual locations say so; for Surfshark, one of the least loaded when none answers). A WireGuard or OpenVPN file sets its own location.
- **Port forwarding** (Private Internet Access): turn it on in **Settings** to let other people reach your torrent app through the VPN. The port is open only for the apps you chose. App VPN can also set it in qBittorrent, when its web interface asks the NAS for no password.
- **Kill switch**: if the VPN drops, the apps are cut off from the internet instead of using your home connection.
- **No DNS or IPv6 leaks**: the apps' DNS goes through the tunnel to the provider's resolver; their IPv6 is blocked.
- **Leak test**: checks the IP, DNS and IPv6 an app really uses.
- **Diagnostics**: download a text file for a bug report from **Settings**; it lists the selected apps and hides your keys and public addresses.
- **Tunnel reserved to the chosen apps**: nothing else on the NAS can use it.
- **Opens in a FygoOS window**, for admins, and follows the FygoOS theme. One package for ARM64 and x86-64, no Docker.

## Install

You need **FygoOS 1.2.1010 or later** (System Settings → Device Information shows your version).

1. Download `appvpn.fpk` from the [latest release](../../releases/latest), or [build it](#build).
2. In FygoOS, open **App Center → Manual install** and pick the file. The package is unsigned, so FygoOS shows a warning. From 0.2.0 on, you can check first that the file was built from this repository, with the [GitHub CLI](https://cli.github.com): `gh attestation verify appvpn.fpk --repo ValentinDoche/appvpn-fygoos`.
3. Open **App VPN** from the desktop, choose your provider and sign in:
   - **Proton VPN**: a WireGuard file, from account.protonvpn.com › Downloads › WireGuard configuration.
   - **Surfshark**: a private key, from your Surfshark account › VPN › Manual setup › Desktop or mobile › WireGuard › I don't have a key pair. Surfshark shows it only once. Create one for the NAS alone: two devices with the same key disturb each other.
   - **NordVPN**: Nord Account › NordVPN › Set up NordVPN manually › Access token.
   - **Private Internet Access**: your username (it looks like `p1234567`) and your password. App VPN saves them on your NAS, to connect again by itself.
   - **ExpressVPN**: an OpenVPN file, with the username and password shown on the same page of your ExpressVPN account (not those of the account).
   - **CyberGhost**: the OpenVPN file that CyberGhost gives you, with its username and password. If the download is a ZIP file, extract it first: App VPN does not open archives. When the certificates and key are files of their own, choose them together with the `.ovpn` file.
   - **IPVanish**: the WireGuard file that IPVanish gives you.
   - **WireGuard file**: a `.conf` file from your provider.
   - **OpenVPN file**: a `.ovpn` file from your provider, with its username and password if it needs them. App VPN refuses files that run a program, use compression or change how OpenVPN is run, and says why.

   The provider logos are trademarks of their owners, shown only to name their service: App VPN is not affiliated with any of them.
4. In **Apps**, turn on the apps that should use the VPN.

App VPN runs as root: it creates the tunnel and the firewall rules. Apps that run as root cannot be selected.

<table>
  <tr>
    <td width="100%"><img src="docs/screenshots/app-center-0.8.0-1.png" alt="App VPN in the App Center"></td>
  </tr>
  <tr>
    <td align="center"><sub>App VPN in the App Center</sub></td>
  </tr>
</table>

## Access

App VPN opens only in its FygoOS window, for admins. It has no port and no external access: it runs as root and controls the NAS's network.

<table>
  <tr>
    <td width="100%"><img src="docs/screenshots/settings-general-0.8.0-1.png" alt="Address in FygoOS"></td>
  </tr>
  <tr>
    <td align="center"><sub>Address in FygoOS</sub></td>
  </tr>
</table>

## Updates

New versions come as new packages. Your sign-in, location and apps are kept. When you uninstall, you choose whether to keep them or delete them. The network rules and the service that blocks the apps at the start of the NAS are always removed.

## Build

Requires Go and [fnpack](https://developer.fnnas.com), on Linux x86-64. `tools/openvpn.sh`, called by `build.sh`, builds the OpenVPN client from pinned sources; it lists the tools it needs.

```bash
FNPACK=/path/to/fnpack bash build.sh
```

Output: `dist/appvpn.fpk`. `tests/integration.sh` installs and runs the x86 package the way FygoOS does.

## How it works

- A WireGuard interface (`appvpn0`) is set up through netlink.
- With an OpenVPN file, App VPN reads the file, writes its own configuration and starts the OpenVPN client of the package as a user without any right. App VPN alone sets the address, the routes and the DNS, and the same rules and kill switch apply.
- Each selected app's user gets an `ip rule uidrange` to a routing table whose default route is the tunnel; local networks are sent back to the normal tables.
- The apps' DNS (port 53) is routed into the tunnel and rewritten to the provider's resolver.
- iptables chains `APPVPN_*` hold the kill switch, the IPv6 block and the rule that reserves the tunnel to the selected apps. With the kill switch on, the routing rules also block the apps, as a second barrier. Every 30 seconds, App VPN puts back what another program removed.
- **When App VPN is stopped, updated or crashes, the chosen apps stay cut off from the internet** as long as the kill switch is on; local access still works. To give them their normal connection back, start App VPN, then turn off the app in **Apps**, or turn off the kill switch or choose **Sign out** in **Settings**. Uninstalling App VPN also removes every rule. With the kill switch off, stopping App VPN removes everything.
- **The chosen apps are blocked from the start of the NAS**, before the network is up, as long as the kill switch is on. They get the internet back once App VPN is connected.
- **If the NAS restarts while App VPN is stopped, the chosen apps stay blocked until App VPN starts**. Local access still works, except by a global IPv6 address of the NAS: until App VPN starts, the address range of your home network is not known. Up to 0.6.0-1, such a restart gave them their normal connection back. The way out: start App VPN and turn off the kill switch or the app, or uninstall App VPN. If it can neither start nor be uninstalled, run `sudo systemctl disable appvpn-boot` over SSH, then restart the NAS and leave App VPN stopped: a start that works, or an update of App VPN, enables the service again.
- With the kill switch off, nothing is blocked at the start. If the block of the start cannot be installed or fails, the NAS starts normally, and the apps use the normal connection until App VPN starts.
- App VPN installs two things outside its package folder: a small system service, `/etc/systemd/system/appvpn-boot.service`, and its folder `/var/lib/appvpn`, with a copy of the program and the list of the users to block. Your VPN sign-in is not in it. Uninstalling App VPN removes both.
- Updating from 0.2.0-1 or older opens the apps for about a second: the uninstall script of the old version, which FygoOS runs during an update, removes the rules. Updating from 0.1.0-8 opens them for longer, from the moment that version stops. Stop the apps during this update if that matters. Later updates keep them blocked.
- If the saved settings are damaged beyond repair, App VPN asks you to sign in and to select your apps again. Until then, the apps that used the VPN stay protected, even if the NAS restarts in between.
- An app being updated, or whose volume is not mounted yet, stays blocked through its last known user.
- The leak test runs a probe as the app's user, so it follows the app's rules. The leak test asks Google which DNS resolver was used, from the app and also from your home connection, to compare them.
- Port forwarding asks Private Internet Access for a port through the tunnel, and keeps the same one from server to server. The firewall lets it in only while an app you chose, and no other program, listens on it. App VPN opens nothing on your home router, and when it sets the port in qBittorrent, it turns off its UPnP, which could.
- The server uses [gateway-fygoos](https://github.com/ValentinDoche/gateway-fygoos) for its FygoOS window.

## Credits

- [WireGuard](https://www.wireguard.com) (kernel module, configured through its netlink API).
- The package contains the [OpenVPN](https://openvpn.net/community/) client (GPL-2.0), built from source, with OpenSSL (Apache-2.0), libcap-ng (LGPL-2.1), musl (MIT) and the compiler runtime of Zig (MIT). License texts in [`package/app/licenses`](package/app/licenses); the sources are attached to each release (`openvpn-sources.tar`).
- Inspired by [gluetun](https://github.com/qdm12/gluetun).
- Provider logos and their colours from [Simple Icons](https://simpleicons.org), except CyberGhost: its own trademarked logo, redrawn from an image supplied by the owner of this project, without any license claim. The names and logos are trademarks of their owners. This package is not affiliated with any VPN provider.
