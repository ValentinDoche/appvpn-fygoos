#!/bin/bash
# Integration test: install and run the built x86 package the way FygoOS does,
# then check the socket, that no port is opened, the desktop entry, and that
# changes are only accepted from the FygoOS window. Used by the release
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
code() { curl -s -m 5 -o /dev/null -w '%{http_code}' "$@"; }
sock() { code --unix-socket "$W/app/app.sock" "$@"; }
post() { sock -X POST -H 'Content-Type: application/json' -H 'X-Requested-With: appvpn' -d '{"killSwitch":true}' "$@"; }
dump() { echo "--- error file"; cat "$W/err" 2>/dev/null; echo "--- logs"; tail -n 30 "$W"/var/*.log 2>/dev/null; }
cleanup() { bash "$W/pkg/cmd/main" stop >/dev/null 2>&1; rm -rf "$W"; }
trap cleanup EXIT

mkdir -p "$W/pkg" "$W/app" "$W/var"
tar -xzf "$PKG" -C "$W/pkg" && tar -xzf "$W/pkg/app.tgz" -C "$W/app" || { echo "FAIL cannot extract $PKG"; exit 1; }
export TRIM_APPDEST="$W/app" TRIM_PKGVAR="$W/var" TRIM_TEMP_LOGFILE="$W/err" TRIM_APPNAME="$APP"
cmd() { bash "$W/pkg/cmd/$1" "${@:2}" >/dev/null 2>&1; echo $?; }

check "no CRLF in cmd/*" 0 "$(grep -l $'\r' "$W"/pkg/cmd/* | wc -l)"
check "cmd/main is executable" yes "$([ -x "$W/pkg/cmd/main" ] && echo yes || echo no)"
check "install form is empty" "\[\]" "$(tr -d '[:space:]' < "$W/pkg/wizard/install")"
check "settings form is empty" "\[\]" "$(tr -d '[:space:]' < "$W/pkg/wizard/config")"

check install_callback 0 "$(cmd install_callback)"
r="$(cmd main start)"; check start 0 "$r"; [ "$r" = 0 ] || dump
check status 0 "$(cmd main status)"
sleep 2
pid="$(cat "$W/var/server.pid")"
check "socket answers" "$OK" "$(sock "http://x$PREFIX/")"
check "no TCP port" 0 "$(ss -Hltnp 2>/dev/null | grep -c "pid=$pid,")"
check "CSP header" 1 "$(curl -s -m 5 -o /dev/null -D - --unix-socket "$W/app/app.sock" "http://x$PREFIX/" | grep -ci '^content-security-policy:')"
check "API state" "$OK" "$(sock "http://x$PREFIX/api/state")"
check "signed out at first" 1 "$(curl -s -m 5 --unix-socket "$W/app/app.sock" "http://x$PREFIX/api/state" | grep -c '"signedIn":false')"
check "change from a non-admin refused" 403 "$(post -H 'X-Trim-Isadmin: false' "http://x$PREFIX/api/options")"
check "change without the header refused" 403 "$(sock -X POST -d '{}' "http://x$PREFIX/api/options")"
check "change from the window accepted" 200 "$(post "http://x$PREFIX/api/options")"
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
