package main

import "testing"

// A program started from a terminal has the terminal's language in its environment: on macOS and Windows the person's is the
// system's own.
func TestTheLanguageIsTheSystems(t *testing.T) {
	english := func(k string) string { return map[string]string{"LANG": "en_US.UTF-8"}[k] }
	none := func(string) string { return "" }
	for _, c := range []struct {
		goos   string
		env    func(string) string
		system string
		want   string
	}{
		{"darwin", english, "tr-TR", "tr"},
		{"windows", english, "tr-TR", "tr"},
		{"linux", english, "tr-TR", "en"},
		{"linux", none, "tr-TR", "tr"},
		{"linux", func(string) string { return "C" }, "", "en"},
		{"darwin", none, "", "en"},
	} {
		if got := systemLanguage(c.goos, c.env, c.system); got != c.want {
			t.Errorf("%s, system %q: %s, not %s", c.goos, c.system, got, c.want)
		}
	}
}
