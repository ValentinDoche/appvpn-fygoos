#!/bin/bash
# Integration test: install and run the built package the way FygoOS does,
# then check the socket, that no port is opened, the desktop entry, and that
# the API only answers the FygoOS window of an admin. Used by the release
# workflow; also runs in WSL. Network rules need root: not tested here (see
# CLAUDE.md, tests on nas01).
#   tests/integration.sh [package.fpk]
set -u
APP=appvpn PREFIX=/app/appvpn OK="200"
PKG="${1:-dist/appvpn.fpk}"
W="$(mktemp -d)"
fails=0

check() { # name, expected (regex), actual
  if [[ "$3" =~ ^($2)$ ]]; then echo "ok   $1 ($3)"; else echo "FAIL $1: got '$3', want '$2'"; fails=$((fails + 1)); fi
}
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

if [ "$fails" -eq 0 ]; then echo "All checks passed."; else echo "$fails check(s) failed."; exit 1; fi
