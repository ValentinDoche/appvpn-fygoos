#!/bin/bash
# The OpenVPN client of the package runs on this machine, with the pinned
# versions and the options chosen in tools/openvpn.sh.
#   tests/openvpn.sh <openvpn-amd64|openvpn-arm64>
set -u
BIN="${1:?the binary to check}"
PINS="$(dirname "$0")/../tools/openvpn.sh"
fails=0

has() { # name, text that must be there
  if grep -qF -- "$2" <<< "$OUT"; then echo "ok   $1 ($2)"; else echo "FAIL $1: no '$2'"; fails=$((fails + 1)); fi
}
pin() { sed -n "s/^$1=//p" "$PINS"; }

OUT="$("$BIN" --version 2>&1)"
case "$BIN" in *-arm64) cpu=aarch64 ;; *) cpu=x86_64 ;; esac
has "OpenVPN client" "OpenVPN $(pin OPENVPN_VERSION) $cpu-"
has "OpenSSL" "library versions: OpenSSL $(pin OPENSSL_VERSION) "
for option in comp_stub=yes dco=no lz4=no lzo=no management=yes pkcs11=no plugins=no port_share=no systemd=no; do
  has "build option" "enable_$option"
done
has "made for this package" "special_build=appvpn-fygoos"
OUT="$("$BIN" --show-ciphers 2>&1)"
has "cipher" AES-256-GCM
has "cipher" AES-256-CBC
if [ "$fails" -gt 0 ]; then "$BIN" --version; exit 1; fi
