package nearby

import (
	"net/netip"
	"testing"
)

func TestWhatIsNearby(t *testing.T) {
	own := []netip.Prefix{netip.MustParsePrefix("2a02:ff0:12:3400::/56"), netip.MustParsePrefix("198.51.100.0/24")}
	for a, want := range map[string]bool{
		"192.168.1.4": true, "10.1.2.3": true, "172.17.0.1": true, "127.0.0.1": true, "::1": true, "fe80::1%eth0": true, "fd00::5": true,
		"100.64.0.1": true, "100.127.255.255": true, "fd7a:115c:a1e0::9": true, "::ffff:192.168.1.4": true,
		"2a02:ff0:12:34ab::77": true, "198.51.100.9": true, // the devices beside it, which have addresses of the internet too
		"192.168.1.4:51000": true, "[fd00::5]:443": true, "[fd00::5]": true,
		"203.0.113.9": false, "100.128.0.1": false, "172.32.0.1": false, "::ffff:203.0.113.9": false, "203.0.113.9:80": false,
		"2a02:ff0:12:3500::1": false, "2001:db8::1": false, "198.51.101.9": false,
	} {
		got, ok := Parse(a)
		if !ok || Is(got, own) != want {
			t.Errorf("%s: nearby is %v", a, !want)
		}
	}
	for _, s := range []string{"", "unknown", "_hidden", "@"} {
		if a, ok := Parse(s); ok {
			t.Errorf("%q is taken for %v", s, a)
		}
	}
}

func TestTheNetworksOfThisComputer(t *testing.T) {
	for _, p := range Own() {
		if p.Bits() == 0 {
			t.Errorf("%v holds the whole internet", p)
		}
	}
}

func TestNamesOfAHomeNetwork(t *testing.T) {
	for host, want := range map[string]bool{
		"nas": true, "nas.local": true, "NAS.Local": true, "nas.lan": true, "nas.home.arpa": true, "localhost": true, "nas.tail0000.ts.net": true,
		"192.168.1.5": true, "100.100.1.1": true, "[fd00::5]": true, "::1": true,
		"kept.example.org": false, "8.8.8.8": false, "local.example.org": false, "2001:db8::1": false, "": false,
	} {
		if got := Host(host); got != want {
			t.Errorf("%q: %v", host, got)
		}
	}
}
