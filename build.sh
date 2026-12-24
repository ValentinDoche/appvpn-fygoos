#!/bin/bash
# Build appvpn.fpk:
#   1. test and compile the server for arm64 and amd64,
#   2. add the OpenVPN client of both, built by tools/openvpn.sh (Linux) or
#      taken from .cache/openvpn/, and always checked,
#   3. pack with fnpack, then fix file modes (fnpack on Windows packs scripts
#      as 0666).
#   FNPACK=/path/to/fnpack ./build.sh
set -e
cd "$(dirname "$0")"
FNPACK="${FNPACK:-fnpack}"

rm -rf package/app/bin
mkdir -p package/app/bin
(cd src && GOOS=linux go vet ./... && go test ./...)
for arch in arm64 amd64; do
  (cd src && CGO_ENABLED=0 GOOS=linux GOARCH=$arch \
    go build -trimpath -ldflags="-s -w" -o "../package/app/bin/appvpn-$arch" .)
done
bash tools/openvpn.sh
install -m 0755 .cache/openvpn/openvpn-arm64 .cache/openvpn/openvpn-amd64 package/app/bin/

(cd package && "$FNPACK" build --nosign)
mkdir -p dist
mv package/*.fpk dist/appvpn.fpk
python -I tools/fixperms.py dist/appvpn.fpk
echo "Built dist/appvpn.fpk ($(sed -n 's/^version=//p' package/manifest))"
