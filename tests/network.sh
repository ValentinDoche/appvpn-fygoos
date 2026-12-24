#!/bin/bash
# Network tests: the real rules, real WireGuard and OpenVPN servers and the real
# program, as root in an empty network namespace. The machine's network is never
# touched.
# Every test must run: a skipped or missing one is a failure, since the most
# important ones need a kernel with WireGuard.
#   (cd src && go build -o ../out/appvpn . && go test -c -o ../out/appvpn.test ./appvpn)
#   cp .cache/openvpn/openvpn-* out/   # built by tools/openvpn.sh
#   sudo bash tests/network.sh out [-test.run=<some tests>]
set -u -o pipefail
FROM="${1:?folder of appvpn, appvpn.test and the OpenVPN client}"
shift
case "$(uname -m)" in aarch64|arm64) ARCH=arm64 ;; *) ARCH=amd64 ;; esac
[ "$(id -u)" = 0 ] || { echo "FAIL not root"; exit 1; }
W="$(mktemp -d)" && [ -n "$W" ] && [ -d "$W" ] || exit 1
trap 'rm -rf "$W"' EXIT
# The selected app's user runs both files too.
chmod 755 "$W" && install -m 755 "$FROM/appvpn" "$FROM/appvpn.test" "$FROM/openvpn-$ARCH" "$W/" || { echo "FAIL files missing in $FROM"; exit 1; }
cd "$W" || exit 1

if [ "$#" -gt 0 ]; then only=("$@"); else only=(-test.run=^TestNetns); fi
# Its own processes too: App VPN kills all those of the OpenVPN client's user, and
# nothing that a test leaves can hold this script. The shell is there to wait for
# the ones whose parent has ended.
APPVPN_NETNS=1 timeout -k 10 900 unshare --net --pid --fork --kill-child --mount-proc \
  bash -c '"$@"; exit $?' bash ./appvpn.test "${only[@]}" -test.v -test.timeout=14m 2>&1 | tee log
status=$?

count() { grep -c -- "$1" log; }
passed="$(count '^--- PASS: TestNetns')"
skipped="$(count '^ *--- SKIP: ')"
expected="$(./appvpn.test -test.list='^TestNetns' | grep -c '^TestNetns')"
echo "network tests: $passed passed, $(count '^--- FAIL: ') failed, $skipped skipped, $expected expected"
[ "$status" -eq 0 ] || { echo "FAIL the tests ended with status $status"; exit 1; }
[ "$skipped" -eq 0 ] || { echo "FAIL a network test was skipped"; exit 1; }
[ "$passed" -gt 0 ] || { echo "FAIL no network test ran"; exit 1; }
[ "$#" -gt 0 ] || [ "$passed" -eq "$expected" ] || { echo "FAIL a network test did not run"; exit 1; }
