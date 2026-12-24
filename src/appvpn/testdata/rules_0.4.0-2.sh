# Every change that App VPN 0.4.0-2 makes to the network: kill switch on, no tunnel,
# app 21001, home prefix 2001:db8:1::/64. Recorded from that version, not written by hand.
set -e
jump() { "$1" -w 5 -t "$2" -C "$3" -j "$4" 2>/dev/null || "$1" -w 5 -t "$2" -I "$3" -j "$4"; }
rule() { ip "$1" rule add "${@:2}" 2>/dev/null || [ $? = 2 ]; } # 2: already there

iptables-restore -w 5 --noflush <<EOF
*filter
:APPVPN_KILL - [0:0]
:APPVPN_ONLY - [0:0]
:APPVPN_IN - [0:0]
:APPVPN_FWD - [0:0]
-A APPVPN_KILL -m mark --mark 0x5c1/0xfff -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 -o lo -d 103.86.96.100 -m mark --mark 0x5c0/0xfff -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 ! -o appvpn0 -p udp --dport 53 -j REJECT
-A APPVPN_KILL -m owner --uid-owner 21001 ! -o appvpn0 -p udp --dport 853 -j REJECT
-A APPVPN_KILL -m owner --uid-owner 21001 ! -o appvpn0 -p tcp --dport 53 -j REJECT
-A APPVPN_KILL -m owner --uid-owner 21001 ! -o appvpn0 -p tcp --dport 853 -j REJECT
-A APPVPN_KILL -m owner --uid-owner 21001 -o lo -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 -o appvpn0 -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 -d 10.0.0.0/8 -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 -d 172.16.0.0/12 -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 -d 192.168.0.0/16 -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 -d 100.64.0.0/10 -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 -d 169.254.0.0/16 -j RETURN
-A APPVPN_KILL -m owner --uid-owner 21001 -j REJECT
-A APPVPN_ONLY ! -o appvpn0 -j RETURN
-A APPVPN_ONLY -m mark --mark 0x5c2/0xfff -j RETURN
-A APPVPN_ONLY -m owner --uid-owner 21001 -j RETURN
-A APPVPN_ONLY -j REJECT
-A APPVPN_IN ! -i appvpn0 -j RETURN
-A APPVPN_IN -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
-A APPVPN_IN -j DROP
-A APPVPN_FWD -i appvpn0 -j DROP
-A APPVPN_FWD -o appvpn0 -j REJECT
COMMIT
*mangle
:APPVPN_MARK - [0:0]
:APPVPN_POST - [0:0]
-A APPVPN_MARK -m mark --mark 0x5c1/0xfff -j RETURN
-A APPVPN_MARK -m owner --uid-owner 21001 -p udp --dport 53 -j MARK --set-xmark 0x5c0/0xfff
-A APPVPN_MARK -m owner --uid-owner 21001 -p tcp --dport 53 -j MARK --set-xmark 0x5c0/0xfff
-A APPVPN_POST ! -o appvpn0 -m mark --mark 0x5c0/0xfff -j DROP
COMMIT
*nat
:APPVPN_DNS - [0:0]
:APPVPN_NAT - [0:0]
-A APPVPN_DNS -m mark --mark 0x5c1/0xfff -j RETURN
-A APPVPN_DNS -m owner --uid-owner 21001 -p udp --dport 53 -j DNAT --to-destination 103.86.96.100
-A APPVPN_DNS -m owner --uid-owner 21001 -p tcp --dport 53 -j DNAT --to-destination 103.86.96.100
-A APPVPN_NAT -o appvpn0 -j MASQUERADE
COMMIT
EOF
jump iptables filter OUTPUT APPVPN_KILL
jump iptables filter OUTPUT APPVPN_ONLY
jump iptables filter INPUT APPVPN_IN
jump iptables filter FORWARD APPVPN_FWD
jump iptables mangle OUTPUT APPVPN_MARK
jump iptables mangle POSTROUTING APPVPN_POST
jump iptables nat OUTPUT APPVPN_DNS
jump iptables nat POSTROUTING APPVPN_NAT
ip6tables-restore -w 5 --noflush <<EOF
*filter
:APPVPN_KILL6 - [0:0]
-A APPVPN_KILL6 -m owner --uid-owner 21001 -p udp --dport 53 -j REJECT
-A APPVPN_KILL6 -m owner --uid-owner 21001 -p udp --dport 853 -j REJECT
-A APPVPN_KILL6 -m owner --uid-owner 21001 -p tcp --dport 53 -j REJECT
-A APPVPN_KILL6 -m owner --uid-owner 21001 -p tcp --dport 853 -j REJECT
-A APPVPN_KILL6 -m owner --uid-owner 21001 -o lo -j RETURN
-A APPVPN_KILL6 -m owner --uid-owner 21001 -d fe80::/10 -j RETURN
-A APPVPN_KILL6 -m owner --uid-owner 21001 -d fc00::/7 -j RETURN
-A APPVPN_KILL6 -m owner --uid-owner 21001 -d 2001:db8:1::/64 -j RETURN
-A APPVPN_KILL6 -m owner --uid-owner 21001 -j REJECT
COMMIT
EOF
jump ip6tables filter OUTPUT APPVPN_KILL6
ip route replace throw 10.0.0.0/8 table 5180
ip route replace throw 172.16.0.0/12 table 5180
ip route replace throw 192.168.0.0/16 table 5180
ip route replace throw 100.64.0.0/10 table 5180
ip route replace throw 169.254.0.0/16 table 5180
ip route replace unreachable default metric 4278198272 table 5180
ip route replace unreachable default metric 4278198272 table 5181
rule -4 priority 5099 fwmark 0x5c0/0xfff lookup 5181
rule -4 priority 5099 fwmark 0x5c2/0xfff lookup 5181
rule -4 priority 5099 uidrange 21001-21001 ipproto udp dport 53 lookup 5181
rule -4 priority 5099 uidrange 21001-21001 ipproto tcp dport 53 lookup 5181
rule -4 priority 5100 uidrange 21001-21001 lookup 5180
ip -6 route replace unreachable default metric 4278198272 table 5182
ip -6 route replace throw fe80::/10 table 5182
ip -6 route replace throw fc00::/7 table 5182
ip -6 route replace throw 2001:db8:1::/64 table 5182
rule -6 priority 5100 uidrange 21001-21001 lookup 5182
