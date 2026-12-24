#!/bin/bash
# Builds the official OpenVPN client for amd64 and arm64: static, from pinned
# archives, always the same bytes (tools/openvpn.sha256).
#   tools/openvpn.sh                   build into .cache/openvpn/, or check what is there
#   tools/openvpn.sh sources <tar>     pack the archives and this script, for the release
# Linux x86-64 only, with: autoconf automake binutils bzip2 curl libtool make
# perl pkg-config xz-utils. The build path is part of the result, so it is
# fixed: /build, which must be writable (sudo install -d -o "$USER" /build).
# A changed pin or option changes the hashes: the build then prints the new
# ones, to commit after a review.
set -euo pipefail
cd "$(dirname "$0")/.."

# Followed by check-upstream.yml, which reads these lines.
OPENVPN_VERSION=2.6.24
OPENVPN_SHA256=159bd402bac1dfba4aafb021bf788be6a18b2238d1214d60fdc6713a72cf1f32
OPENSSL_VERSION=3.5.10
OPENSSL_SHA256=809c73022dfbda5dc7c6c6908cb838d59cbbace61c02f4e6b5cbf0b3c456ca03
LIBCAPNG_VERSION=0.9.6
LIBCAPNG_SHA256=399040138e0ca62fa2bcabd63da9af4431a246ef7a654561a0ca3cb00010a539
# Zig is the C cross-compiler; its archive also holds the source of musl.
ZIG_VERSION=0.16.0
ZIG_SHA256=70e49664a74374b48b51e6f3fdfbf437f6395d42509050588bd49abe52ba3d00

ROOT="$PWD" OUT="$PWD/.cache/openvpn" HASHES="$PWD/tools/openvpn.sha256"
B=/build/openvpn ZIG=/build/zig
OPENVPN="openvpn-$OPENVPN_VERSION.tar.gz" OPENSSL="openssl-$OPENSSL_VERSION.tar.gz"
LIBCAPNG="libcap-ng-$LIBCAPNG_VERSION.tar.gz" ZIGCC="zig-x86_64-linux-$ZIG_VERSION.tar.xz"
export SOURCE_DATE_EPOCH=1765843200 ZERO_AR_DATE=1 LC_ALL=C TZ=UTC
export ZIG_GLOBAL_CACHE_DIR=/build/zig-cache ZIG_LOCAL_CACHE_DIR=/build/zig-cache

fail() { echo "tools/openvpn.sh: $*" >&2; exit 1; }
quiet() { # log, command...: shows the log only when the command fails
  local log="$1"; shift
  "$@" > "$log" 2>&1 || { tail -n 40 "$log"; fail "failed: $*"; }
}
unpack() { mkdir -p "$2"; tar -xf "$OUT/src/$1" -C "$2" --strip-components=1; }

fetch() { # file, SHA-256, URL
  local file="$OUT/src/$1"
  mkdir -p "$OUT/src"
  if ! echo "$2  $file" | sha256sum -c --status 2>/dev/null; then
    curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 "$3" -o "$file.part"
    echo "$2  $file.part" | sha256sum -c --quiet || fail "$1 is not the pinned archive"
    mv "$file.part" "$file"
  fi
}
fetch_all() {
  fetch "$OPENVPN" "$OPENVPN_SHA256" "https://github.com/OpenVPN/openvpn/releases/download/v$OPENVPN_VERSION/$OPENVPN"
  fetch "$OPENSSL" "$OPENSSL_SHA256" "https://github.com/openssl/openssl/releases/download/openssl-$OPENSSL_VERSION/$OPENSSL"
  fetch "$LIBCAPNG" "$LIBCAPNG_SHA256" "https://github.com/stevegrubb/libcap-ng/archive/refs/tags/v$LIBCAPNG_VERSION.tar.gz"
  fetch "$ZIGCC" "$ZIG_SHA256" "https://ziglang.org/download/$ZIG_VERSION/$ZIGCC"
}

license() { # text of the package, the same in the archive
  cmp "$ROOT/package/app/licenses/$1" "$2" || fail "the license of $1 changed: read it, then copy it to package/app/licenses/"
}

build() { # amd64|arm64, x86_64|aarch64
  local target="$2-linux-musl" prefix="$B/prefix" jobs flags tool
  jobs="-j$(nproc)"
  rm -rf "$B"; mkdir -p "$B/bin" "$prefix/lib" "$prefix/include"
  for tool in cc ar ranlib; do
    printf '#!/bin/sh\nexec %s/zig %s "$@"\n' "$ZIG" "$tool" > "$B/bin/$target-$tool"
  done
  # shellcheck disable=SC2016 # "$@" is for the wrapper
  printf '#!/bin/sh\nexec %s/zig cc -target %s "$@"\n' "$ZIG" "$target" > "$B/bin/$target-cc"
  chmod +x "$B"/bin/*
  local -x PATH="$B/bin:$PATH" CC="$target-cc" AR="$target-ar" RANLIB="$target-ranlib"
  flags="-Os -g0 -fPIE -fstack-protector-strong -D_FORTIFY_SOURCE=2 -ffile-prefix-map=$B=. -ffunction-sections -fdata-sections"

  # OpenVPN loads openssl.cnf whatever the options: /nonexistent, so that no
  # app can write it.
  unpack "$OPENSSL" "$B/ssl"; cd "$B/ssl"
  # shellcheck disable=SC2086 # the flags are words
  quiet "$B/ssl-configure.log" ./Configure "linux-$2" --prefix=/nonexistent --openssldir=/nonexistent --libdir=lib \
    no-shared no-module no-dso no-engine no-tests no-apps no-docs no-autoload-config no-quic no-comp no-ssl3 no-dtls1 \
    no-srp no-psk no-cms no-ts no-ocsp no-ct no-capieng no-idea no-seed no-camellia no-aria no-sm2 no-sm3 no-sm4 \
    no-whirlpool no-rc2 no-rc4 $flags
  quiet "$B/ssl.log" make "$jobs" build_libs
  cp -r include/openssl "$prefix/include/"; cp libssl.a libcrypto.a "$prefix/lib/"

  unpack "$LIBCAPNG" "$B/cap"; cd "$B/cap"
  touch NEWS # wanted by automake
  quiet "$B/cap-autoreconf.log" autoreconf -fi
  quiet "$B/cap-configure.log" ./configure --host="$target" --prefix="$prefix" --disable-shared --enable-static \
    --without-python3 --disable-cap-audit CFLAGS="$flags"
  quiet "$B/cap.log" make "$jobs" -C src libcap-ng.la
  cp src/.libs/libcap-ng.a "$prefix/lib/"; cp src/cap-ng.h "$prefix/include/"

  # comp-stub: a server that says "no compression" is accepted, one that
  # compresses is refused.
  unpack "$OPENVPN" "$B/ov"; cd "$B/ov"
  quiet "$B/ov-configure.log" ./configure --host="$target" --with-crypto-library=openssl \
    --disable-lzo --disable-lz4 --enable-comp-stub --disable-plugins --disable-plugin-auth-pam \
    --disable-plugin-down-root --disable-pkcs11 --disable-systemd --disable-dco --disable-port-share \
    --disable-debug --disable-unit-tests --with-special-build=appvpn-fygoos \
    OPENSSL_CFLAGS="-I$prefix/include" OPENSSL_LIBS="-L$prefix/lib -lssl -lcrypto" \
    LIBCAPNG_CFLAGS="-I$prefix/include" LIBCAPNG_LIBS="-L$prefix/lib -lcap-ng" \
    CFLAGS="$flags" LDFLAGS="-static-pie -Wl,--gc-sections -Wl,-z,relro,-z,now -s"
  quiet "$B/ov.log" make "$jobs"
  cp src/openvpn/openvpn "$OUT/openvpn-$1"

  license openvpn.txt COPYING; license openvpn-GPL-2.txt COPYRIGHT.GPL
  license openssl.txt "$B/ssl/LICENSE.txt"; license libcap-ng-LGPL-2.1.txt "$B/cap/COPYING.LIB"
  license musl.txt "$ZIG/lib/libc/musl/COPYRIGHT"; license zig.txt "$ZIG/LICENSE"
  cd "$ROOT"
}

if [ "${1:-}" = sources ]; then
  tar="${2:?where to write the archive}"
  fetch_all
  stage="$(mktemp -d)"; trap 'rm -rf "$stage"' EXIT
  mkdir "$stage/tools"
  cp "$OUT/src/$OPENVPN" "$OUT/src/$OPENSSL" "$OUT/src/$LIBCAPNG" "$OUT/src/$ZIGCC" "$stage/"
  cp tools/openvpn.sh tools/openvpn.sha256 "$stage/tools/"
  mkdir -p "$(dirname "$tar")"
  tar --sort=name --mtime="@$SOURCE_DATE_EPOCH" --owner=0 --group=0 --numeric-owner --mode=u=rwX,go=rX \
    -cf "$tar" --transform "s,^\.,openvpn-sources-$OPENVPN_VERSION," -C "$stage" .
  exit
fi

verify() { (cd "$OUT" && sha256sum -c "$@" "$HASHES"); }
if [ -d "$OUT" ] && verify --status 2>/dev/null; then echo "OpenVPN $OPENVPN_VERSION is already built."; exit; fi
[ "$(uname -sm)" = "Linux x86_64" ] || fail "build it on Linux x86-64 (WSL, Docker), or put the files of the CI artifact \"openvpn\" in .cache/openvpn/"
for tool in autoreconf automake libtoolize pkg-config make perl curl xz; do
  command -v "$tool" > /dev/null || fail "$tool is missing"
done
{ mkdir -p /build && [ -w /build ]; } 2>/dev/null || fail "/build is not writable: sudo install -d -o \"\$USER\" /build"
fetch_all
rm -rf "$ZIG"; unpack "$ZIGCC" "$ZIG"
build amd64 x86_64
build arm64 aarch64
rm -rf "$B" "$ZIG" /build/zig-cache
(cd "$OUT" && sha256sum openvpn-amd64 openvpn-arm64)
verify --quiet || fail "not the expected binaries (tools/openvpn.sha256)"
echo "Built OpenVPN $OPENVPN_VERSION."
