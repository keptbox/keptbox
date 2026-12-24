package desktop

import "testing"

// A Mac calls itself "ada-mac.local" on its own network: the folder made for it on the server is "ada-mac".
func TestTheComputersNameIsWithoutItsNetwork(t *testing.T) {
	for host, want := range map[string]string{"ada-mac.local": "ada-mac", "laptop": "laptop", "pc.example.com": "pc.example.com", ".local": ".local", "": ""} {
		if got := computerName(host); got != want {
			t.Errorf("%q: %q, not %q", host, got, want)
		}
	}
}
