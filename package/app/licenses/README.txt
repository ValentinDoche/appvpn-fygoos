This package contains the OpenVPN client, run by App VPN as a separate program:
bin/openvpn-amd64 and bin/openvpn-arm64. It is built from the unmodified
sources of these projects, linked into one static binary:

  OpenVPN      GPL-2.0-only, with linking exceptions   openvpn.txt, openvpn-GPL-2.txt
  OpenSSL      Apache-2.0                              openssl.txt
  libcap-ng    LGPL-2.1-or-later                       libcap-ng-LGPL-2.1.txt
  musl         MIT                                     musl.txt
  Zig          MIT (compiler runtime)                  zig.txt

The exact sources and the build script are in openvpn-sources.tar, attached to
the release of this package:
https://github.com/ValentinDoche/appvpn-fygoos/releases

OpenVPN is a trademark of OpenVPN Inc. This package is not affiliated with it.
