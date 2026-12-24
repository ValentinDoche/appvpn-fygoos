#!/bin/bash
# Integration test: install and run the built package the way FygoOS does,
# then check the socket, that no port is opened, the desktop entry, and that
# the API only answers the FygoOS window of an admin. Used by the release
# workflow; also runs in WSL. The rules during an upgrade and an uninstall are
# checked as root in a network namespace of their own: the machine's network is
# never touched.
#   tests/integration.sh [package.fpk]
set -u
APP=appvpn PREFIX=/app/appvpn OK="200"
fails=0

check() { # name, expected (regex), actual
  if [[ "$3" =~ ^($2)$ ]]; then echo "ok   $1 ($3)"; else echo "FAIL $1: got '$3', want '$2'"; fails=$((fails + 1)); fi
}

# ---------- In the network namespace: integration.sh --network <folder> ----------
APP_UID=21001 OTHER_UID=21002 # a selected app, another one
chain_count() {
  { for t in filter nat mangle; do iptables -w 5 -t "$t" -S; done; ip6tables -w 5 -S; } | grep -c '^-N APPVPN_'
}
rule_count() { { ip -4 rule; ip -6 rule; } | grep -c "uidrange $APP_UID-$APP_UID .*lookup 518[0-2]"; }
reaches_home() { ip route get 1.1.1.1 uid "$1" >/dev/null 2>&1; }
# protection: what stands between the selected app and the home connection.
protection() {
  local fw=no route=no
  iptables -w 5 -S APPVPN_KILL 2>/dev/null | grep -q -- "--uid-owner $APP_UID -j REJECT" && fw=yes
  reaches_home "$APP_UID" || route=yes
  echo "chains=$(chain_count) rules=$(rule_count) firewall=$fw routing=$route"
}
BLOCKED="chains=10 rules=12 firewall=yes routing=yes" OPEN="chains=0 rules=0 firewall=no routing=no"
script() { bash "$W/pkg/cmd/$1" "${@:2}" >/dev/null 2>&1; echo $?; }
settings() { # kill switch
  printf '{"version":1,"provider":"nordvpn","token":"test","apps":["mine"],"appUids":{"mine":%s},"killSwitch":%s,"blockIPv6":true}' "$APP_UID" "$1" > "$TRIM_PKGVAR/config.json"
  cp "$TRIM_PKGVAR/config.json" "$TRIM_PKGVAR/config.json.bak"
}
OPENVPN_UID=2000005180
openvpn_settings() { # the certificate was made for the tests, its key is not kept
  local ca="MIH8MIGvoAMCAQICAQcwBQYDK2VwMA0xCzAJBgNVBAMTAmNhMCAXDTIwMDEwMTAwMDAwMFoYDzIwOTAwMTAxMDAwMDAwWjANMQswCQYDVQQDEwJjYTAqMAUGAytlcAMhAIqI4910CfGV/VLbLTy6XXLKZwm/HZQSG/N0iAG0D29cozIwMDAPBgNVHRMBAf8EBTADAQH/MB0GA1UdDgQWBBQ0dQ+YvVn8/JRtpFqqvpM74VSktTAFBgMrZXADQQDcDdSeJnnT0rbajKVmc0jSpibxyS9KjrFboH9MjF+5iX9jaMLpXUBjuy32oNQA8c1FXQUsWCH+jdlwhsF4/r4F"
  printf '{"version":1,"provider":"openvpn","username":"test","password":"test","conf":"%s","apps":["mine"],"appUids":{"mine":%s},"killSwitch":true,"blockIPv6":true}' \
    "client\\ndev tun\\nremote 203.0.113.9 1194\\nauth-user-pass\\n<ca>\\n-----BEGIN CERTIFICATE-----\\n$ca\\n-----END CERTIFICATE-----\\n</ca>\\n" "$APP_UID" > "$TRIM_PKGVAR/config.json"
  cp "$TRIM_PKGVAR/config.json" "$TRIM_PKGVAR/config.json.bak"
}
# openvpn_client: the user and the rights of the client that runs, waited for up
# to $1 tenths of a second (50 when not given). Found in its own namespace only.
openvpn_client() {
  local n dir
  for ((n = 0; n < ${1:-50}; n++)); do
    for dir in /proc/[0-9]*; do
      [ "$(readlink "$dir/exe" 2>/dev/null)" = "$(readlink -f "$W/app/bin/openvpn-$ARCH")" ] || continue
      awk '$1 == "Uid:" { u = $3 } $1 == "CapEff:" { printf "Uid: %s CapEff: %s\n", u, $2 }' "$dir/status"
      return
    done
    sleep 0.1
  done
}
# upgrade runs the scripts in the order of FygoOS 1.2.1202, the binaries being
# replaced in between. $1: yes when the uninstall script is an old one, which
# removes the rules; $2: name of the checks.
upgrade() {
  local step
  export TRIM_APP_STATUS=UPGRADE TRIM_OLD_APPVER=0.3.0-1
  for step in "main stop" upgrade_init uninstall_init uninstall_callback install_init install_callback upgrade_callback "main start"; do
    [ "$step" = install_init ] && mv "$W/app/bin" "$W/app/bin.new"
    [ "$step" = install_callback ] && mv "$W/app/bin.new" "$W/app/bin"
    if [ "$1" = yes ] && [ "$step" = uninstall_callback ]; then
      "$W"/app/bin/appvpn-"$ARCH" -cleanup >/dev/null 2>&1
      check "$2, old uninstall script opens the apps" "$OPEN" "$(protection)"
      continue
    fi
    # shellcheck disable=SC2086 # "main stop" is two words
    check "$2, $step" 0 "$(script $step)"
    if [ "$1" = yes ] && [ "$step" = install_init ]; then continue; fi
    check "$2, blocked after $step" "$BLOCKED" "$(protection)"
  done
  unset TRIM_APP_STATUS TRIM_OLD_APPVER
}
network_checks() {
  local config watch
  ip link set lo up
  ip link add home0 type veth peer name home1 && ip link set home0 up && ip link set home1 up &&
    ip addr add 192.168.1.2/24 dev home0 && ip route add default via 192.168.1.1
  settings true
  check "no rules at first" "$OPEN" "$(protection)"
  check "start with an app selected" 0 "$(script main start)"
  check "the selected app is blocked" "$BLOCKED" "$(protection)"
  check "another app is not" yes "$(reaches_home "$OTHER_UID" && echo yes)"

  # Asked without a pause: not even a short gap is allowed.
  watch="$TRIM_PKGVAR/watch"; : > "$watch"; : > "$watch.on"
  while [ -e "$watch.on" ]; do reaches_home "$APP_UID" && echo open || echo blocked; done >> "$watch" &
  upgrade no "upgrade"
  rm "$watch.on"; wait $!
  check "the app was watched during the upgrade" yes "$([ "$(grep -c blocked "$watch")" -gt 50 ] && echo yes)"
  check "the app was never open during the upgrade" 0 "$(grep -c open "$watch")"
  check "the settings are kept" yes "$(grep -q '"mine"' "$TRIM_PKGVAR/config.json" && echo yes)"
  upgrade yes "upgrade from an old version"

  check "stop" 0 "$(script main stop)"
  config="$(cat "$TRIM_PKGVAR/config.json")"
  check "an upgrade never deletes the settings" 0 "$(TRIM_APP_STATUS=UPGRADE wizard_delete_data=true script uninstall_callback)"
  check "they are the same" yes "$([ "$config" = "$(cat "$TRIM_PKGVAR/config.json")" ] && echo yes)"
  check "blocked before the uninstall" "$BLOCKED" "$(protection)"
  check "install_callback of a new install" 0 "$(script install_callback)"

  printf '{' | tee "$TRIM_PKGVAR/config.json" > "$TRIM_PKGVAR/config.json.bak"
  check "upgrade with unreadable settings" 0 "$(TRIM_APP_STATUS=UPGRADE script install_callback)"
  check "the rules stay" "$BLOCKED" "$(protection)"
  settings false
  check "upgrade with the kill switch off" 0 "$(TRIM_APP_STATUS=UPGRADE script install_callback)"
  check "the apps are not blocked" "$OPEN" "$(protection)"

  # The OpenVPN client of the package, with a server that does not answer.
  openvpn_settings
  check "start with an OpenVPN file" 0 "$(script main start)"
  check "the OpenVPN client runs without any right" "Uid: $OPENVPN_UID CapEff: 0000000000000000" "$(openvpn_client)"
  check "the selected app is blocked meanwhile" "$BLOCKED" "$(protection)"
  check "stop with an OpenVPN file" 0 "$(script main stop)"
  check "no OpenVPN client after the stop" "" "$(openvpn_client 1)"
  check "no OpenVPN folder nor interface after the stop" 0 "$({ ls -d /run/appvpn-openvpn-*; ip -o link show appvpn0; } 2>/dev/null | wc -l)"

  settings true
  check "upgrade with the rules gone" 0 "$(TRIM_APP_STATUS=UPGRADE script install_callback)"
  check "the apps are blocked again" "$BLOCKED" "$(protection)"
  check "uninstall" 0 "$(script uninstall_callback)"
  check "the uninstall removes every rule" "$OPEN" "$(protection)"
  check "no route left" 0 "$({ ip -4 route show table all; ip -6 route show table all; } | grep -c 'table 518')"
}
case "$(uname -m)" in aarch64|arm64) ARCH=arm64 ;; *) ARCH=amd64 ;; esac
if [ "${1:-}" = --network ]; then
  W="$2"
  export TRIM_APPDEST="$W/app" TRIM_PKGVAR="$W/netvar" TRIM_TEMP_LOGFILE="$W/err" TRIM_APPNAME="$APP"
  trap 'bash "$W/pkg/cmd/main" stop >/dev/null 2>&1' EXIT
  network_checks
  [ "$fails" -eq 0 ]
  exit
fi

# ---------- The package ----------
PKG="${1:-dist/appvpn.fpk}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
W="$(mktemp -d)"
# The daemon only trusts root on the socket (no -socket-uids): FygoOS is played
# by root, a rogue app by an ordinary user.
as_root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo -n "$@"; fi; }
as_user() { if [ "$(id -u)" = 0 ]; then setpriv --reuid 65534 --regid 65534 --clear-groups "$@"; else "$@"; fi; }
CODE=(curl -s -m 5 -o /dev/null -w '%{http_code}' --unix-socket "$W/app/app.sock")
ADMIN=(-H 'X-Trim-Isadmin: true')
CHANGE=(-X POST -H 'Content-Type: application/json' -H 'X-Requested-With: appvpn' -d '{"killSwitch":true}')
sock() { as_root "${CODE[@]}" "$@"; }
rogue() { as_user "${CODE[@]}" "$@"; }
headers() { as_root curl -s -m 5 -o /dev/null -D - --unix-socket "$W/app/app.sock" "$@"; }
dump() { echo "--- error file"; cat "$W/err" 2>/dev/null; echo "--- logs"; tail -n 30 "$W"/var/*.log 2>/dev/null; }
cleanup() { bash "$W/pkg/cmd/main" stop >/dev/null 2>&1; rm -rf "$W"; }
trap cleanup EXIT

mkdir -p "$W/pkg" "$W/app" "$W/var"
chmod 755 "$W" "$W/app" # any local user reaches the socket, as on FygoOS
tar -xzf "$PKG" -C "$W/pkg" && tar -xzf "$W/pkg/app.tgz" -C "$W/app" || { echo "FAIL cannot extract $PKG"; exit 1; }
export TRIM_APPDEST="$W/app" TRIM_PKGVAR="$W/var" TRIM_TEMP_LOGFILE="$W/err" TRIM_APPNAME="$APP"
cmd() { bash "$W/pkg/cmd/$1" "${@:2}" >/dev/null 2>&1; echo $?; }

check "no CRLF in cmd/*" 0 "$(grep -l $'\r' "$W"/pkg/cmd/* | wc -l)"
check "cmd/main is executable" yes "$([ -x "$W/pkg/cmd/main" ] && echo yes || echo no)"
check "OpenVPN client of both architectures, executable" yes "$([ -x "$W/app/bin/openvpn-arm64" ] && [ -x "$W/app/bin/openvpn-amd64" ] && echo yes || echo no)"
check "OpenVPN client, expected binaries" 0 "$(cd "$W/app/bin" && sha256sum -c --quiet "$ROOT/tools/openvpn.sha256" >/dev/null 2>&1; echo $?)"
bash "$ROOT/tests/openvpn.sh" "$W/app/bin/openvpn-$ARCH" || fails=$((fails + 1))
for f in README openvpn openvpn-GPL-2 openssl libcap-ng-LGPL-2.1 musl zig; do
  check "license text $f" yes "$([ -s "$W/app/licenses/$f.txt" ] && echo yes || echo no)"
done
check "no install or settings form" 0 "$(ls "$W/pkg/wizard/install" "$W/pkg/wizard/config" 2>/dev/null | wc -l)"

touch "$W/var/server.log" && chmod 700 "$W/var/server.log" # as left by 0.2.0
check install_callback 0 "$(cmd install_callback)"
r="$(cmd main start)"; check start 0 "$r"; [ "$r" = 0 ] || dump
check status 0 "$(cmd main status)"
sleep 2
pid="$(cat "$W/var/server.pid")"
check "socket answers" "$OK" "$(sock "http://x$PREFIX/")"
check "no TCP port" 0 "$(ss -Hltnp 2>/dev/null | grep -c "pid=$pid,")"
check "CSP header" 1 "$(headers "http://x$PREFIX/" | grep -ci "^content-security-policy:.*frame-ancestors 'self'")"
check "CSP header on a refusal" 1 "$(headers "http://x$PREFIX/api/state" | grep -ci '^content-security-policy:')"
check "API state" "$OK" "$(sock "${ADMIN[@]}" "http://x$PREFIX/api/state")"
check "signed out at first" 1 "$(as_root curl -s -m 5 "${ADMIN[@]}" --unix-socket "$W/app/app.sock" "http://x$PREFIX/api/state" | grep -c '"signedIn":false')"
check "state without the admin header refused" 403 "$(sock "http://x$PREFIX/api/state")"
check "state for another local user refused" 403 "$(rogue "${ADMIN[@]}" "http://x$PREFIX/api/state")"
check "change from another local user refused" 403 "$(rogue "${CHANGE[@]}" "${ADMIN[@]}" "http://x$PREFIX/api/options")"
check "refused user logged once" 1 "$(grep -c 'refused socket peer uid=' "$W/var/server.log")"
check "change from a non-admin refused" 403 "$(sock "${CHANGE[@]}" -H 'X-Trim-Isadmin: false' "http://x$PREFIX/api/options")"
check "change without the admin header refused" 403 "$(sock "${CHANGE[@]}" "http://x$PREFIX/api/options")"
check "change with two admin headers refused" 403 "$(sock "${CHANGE[@]}" "${ADMIN[@]}" -H 'X-Trim-Isadmin: false' "http://x$PREFIX/api/options")"
check "change without X-Requested-With refused" 403 "$(sock -X POST "${ADMIN[@]}" -d '{}' "http://x$PREFIX/api/options")"
check "change from the window accepted" 200 "$(sock "${CHANGE[@]}" "${ADMIN[@]}" "http://x$PREFIX/api/options")"
DIAG=(-X POST -H 'X-Requested-With: appvpn')
check "diagnostics without the admin header refused" 403 "$(sock "${DIAG[@]}" "http://x$PREFIX/api/diagnostics")"
check "diagnostics without X-Requested-With refused" 403 "$(sock -X POST "${ADMIN[@]}" "http://x$PREFIX/api/diagnostics")"
check "diagnostics for another local user refused" 403 "$(rogue "${DIAG[@]}" "${ADMIN[@]}" "http://x$PREFIX/api/diagnostics")"
check "diagnostics from the window accepted" 200 "$(sock "${DIAG[@]}" "${ADMIN[@]}" -m 30 "http://x$PREFIX/api/diagnostics")"
check "log readable by owner only" 600 "$(stat -c %a "$W/var/server.log" 2>/dev/null)"
check "config readable by owner only" 600 "$(stat -c %a "$W/var/config.json" 2>/dev/null)"
check "desktop entry is a window" 1 "$(grep -c '"type": "iframe"' "$W/app/ui/config")"
check "desktop entry for admins" 1 "$(grep -c '"allUsers": false' "$W/app/ui/config")"

echo port_access=true > "$W/var/settings"
check upgrade_callback 0 "$(cmd upgrade_callback)"
check "old port settings removed" no "$([ -e "$W/var/settings" ] && echo yes || echo no)"

check stop 0 "$(cmd main stop)"
check "status after stop" 3 "$(cmd main status)"
check "socket removed" no "$([ -e "$W/app/app.sock" ] && echo yes || echo no)"

check "uninstall keeps the sign-in" yes "$(wizard_delete_data=false cmd uninstall_callback >/dev/null; [ -e "$W/var/config.json" ] && echo yes || echo no)"
# TRIM_PKGVAR is under /tmp here: the callback must refuse to delete outside /vol* and /var/apps.
check "uninstall deletes only real app folders" yes "$(wizard_delete_data=true cmd uninstall_callback >/dev/null; [ -e "$W/var/config.json" ] && echo yes || echo no)"

mkdir "$W/netvar"
# Outside its own namespace this part would change the machine's network.
as_root unshare -n bash "$(readlink -f "$0")" --network "$W" || { echo "FAIL network checks"; fails=$((fails + 1)); }

if [ "$fails" -eq 0 ]; then echo "All checks passed."; else echo "$fails check(s) failed."; exit 1; fi
