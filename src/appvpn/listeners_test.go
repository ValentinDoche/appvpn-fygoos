package appvpn

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

const socketTitles = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"

func TestTheListeningSocketsAreReadWithTheirUsers(t *testing.T) {
	tcp := socketTitles +
		"   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000   958        0 1234 1 0000000000000000 100 0 0 10 0\n" +
		"   1: 00000000:B7C7 00000000:0000 0A 00000000:00000000 00:00000000 00000000 21001        0 1235 1 0000000000000000 100 0 0 10 0\n" +
		"   2: 0201A8C0:B7C7 0101A8C0:0050 01 00000000:00000000 00:00000000 00000000     0        0 1236 1 0000000000000000 20 4 30 10 -1\n\n"
	got, err := parseListeners("tcp", tcp)
	want := []listener{{"tcp", netip.MustParseAddrPort("127.0.0.1:8080"), 958}, {"tcp", netip.MustParseAddrPort("0.0.0.0:47047"), 21001}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("tcp: %+v, %v", got, err)
	}
	udp6 := socketTitles +
		"  10: 00000000000000000000000000000000:B7C7 00000000000000000000000000000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 1 2 0 0\n" +
		"  11: 0000000000000000FFFF00000200050A:B7C7 00000000000000000000000000000000:0000 07 00000000:00000000 00:00000000 00000000     5        0 1 2 0 0\n" +
		"  12: B80D0120000000000000000001000000:0035 B80D0120000000000000000002000000:0035 01 00000000:00000000 00:00000000 00000000     0        0 1 2 0 0\n"
	got, err = parseListeners("udp", udp6)
	want = []listener{{"udp", netip.MustParseAddrPort("[::]:47047"), 0}, {"udp", netip.MustParseAddrPort("10.5.0.2:47047"), 5}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("udp6: %+v, %v", got, err)
	}
	for _, line := range []string{"0: 0100007F:1F90 0 0A", "0: 01:1F90 0 0A 0 0 0 1 0", "0: 0100007F 0 0A 0 0 0 1 0", "0: 0100007F:1F90 0 0A 0 0 0 x 0"} {
		if got, err := parseListeners("tcp", socketTitles+line); err == nil {
			t.Errorf("%q is read as %+v", line, got)
		}
	}
}

func FuzzParseListeners(f *testing.F) {
	f.Add(socketTitles + "0: 0100007F:1F90 0 0A 0 0 0 1 0")
	f.Fuzz(func(t *testing.T, text string) {
		list, err := parseListeners("tcp", text)
		if err == nil && strings.Count(text, "\n") < len(list) {
			t.Errorf("%d sockets", len(list))
		}
	})
}

func listenersOf(t *testing.T, text string) (list []listener) {
	t.Helper()
	for _, s := range strings.Fields(text) { // proto/address/uid
		f := strings.Split(s, "/")
		uid := map[string]int{"app": 21001, "app2": 21003, "other": 21002, "root": 0}[f[2]]
		list = append(list, listener{f[0], netip.MustParseAddrPort(f[1]), uid})
	}
	return list
}

func TestAPortIsOpenOnlyWhileAllItsListenersAreChosenApps(t *testing.T) {
	addr := netip.MustParseAddrPort("10.5.0.2:47047")
	for name, c := range map[string]struct {
		sockets  string
		tcp, udp bool
		foreign  bool
	}{
		"nobody":                          {"", false, false, false},
		"the app":                         {"tcp/0.0.0.0:47047/app udp/0.0.0.0:47047/app", true, true, false},
		"on the tunnel's address":         {"tcp/10.5.0.2:47047/app", true, false, false},
		"on every IPv6 address":           {"udp/[::]:47047/app", false, true, false},
		"two chosen apps":                 {"tcp/0.0.0.0:47047/app udp/0.0.0.0:47047/app2", true, true, false},
		"only on the NAS":                 {"tcp/127.0.0.1:47047/app", false, false, false},
		"only on the home network":        {"tcp/192.168.1.2:47047/app", false, false, false},
		"another port":                    {"tcp/0.0.0.0:47048/app tcp/0.0.0.0:47048/root", false, false, false},
		"another program":                 {"tcp/0.0.0.0:47047/other", false, false, true},
		"another program, other protocol": {"tcp/0.0.0.0:47047/app udp/0.0.0.0:47047/root", false, false, true},
		"another program, other address":  {"tcp/10.5.0.2:47047/app tcp/192.168.1.2:47047/root", false, false, true},
	} {
		use := usersOf(listenersOf(t, c.sockets), addr, []int{21001, 21003})
		if open := use.open(47047); open.isOpen("tcp") != c.tcp || open.isOpen("udp") != c.udp || use.foreign != c.foreign {
			t.Errorf("%s: %+v, %+v", name, use, open)
		}
	}
}

func TestANewPortMustBeFreeOrAlreadyTheOneOfTheTorrentApp(t *testing.T) {
	for sockets, want := range map[string]bool{
		"":                         true,
		"tcp/0.0.0.0:47048/root":   true,
		"tcp/127.0.0.1:47047/root": false,
		"udp/0.0.0.0:47047/other":  false,
		"tcp/0.0.0.0:47047/app":    false, // maybe its web interface
		"udp/0.0.0.0:47047/app tcp/0.0.0.0:47047/app":      true,
		"udp/0.0.0.0:47047/app tcp/192.168.1.2:47047/root": false,
	} {
		if got := canTake(listenersOf(t, sockets), 47047, []int{21001}); got != want {
			t.Errorf("%q: %v", sockets, got)
		}
	}
}
