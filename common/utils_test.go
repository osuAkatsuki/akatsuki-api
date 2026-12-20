package common

import "testing"

func TestSafeUsername(t *testing.T) {
	tests := []struct {
		name string
		arg  string
		want string
	}{
		{"noChange", "no_change", "no_change"},
		{"toLower", "Change_Me", "change_me"},
		{"complete", "La_M a m m a_putt na", "la_m_a_m_m_a_putt_na"},
	}
	for _, tt := range tests {
		if got := SafeUsername(tt.arg); got != tt.want {
			t.Errorf("%q. SafeUsername() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestWithoutOldDomain(t *testing.T) {
	for _, test := range []struct{ text, want string }{
		{"[url=https://akatsuki.pw/u/6021]me[/url]", "[url=https://akatsuki.gg/u/6021]me[/url]"},
		{"https://relax.akatsuki.pw/u/1626?mode=0", "https://akatsuki.gg/u/1626?rx=1&mode=0"},
		{"[url=https://relax.akatsuki.pw/u/1588]b[/url]", "[url=https://akatsuki.gg/u/1588?rx=1]b[/url]"},
		{"https://akatsuki.pw/rx/u/21933?mode=0", "https://akatsuki.gg/u/21933?rx=1&mode=0"},
		{"https://www.akatsuki.pw/rx/u/Sour", "https://akatsuki.gg/u/Sour?rx=1"},
		{"https://relax.akatsuki.pw/rx/u/9", "https://akatsuki.gg/u/9?rx=1"},
		{"https://akatſuki.pw/u/1", "https://akatsuki.gg/u/1"},
		{"https://relax.akatsuki.pw/clans/invite/x", "https://akatsuki.gg/clans/invite/x"},
		{"[img]https://a.relax.akatsuki.pw/1588[/img] https://a.akatsuki.pw/2", "[img]https://a.akatsuki.gg/1588[/img] https://a.akatsuki.gg/2"},
		{"Akatsuki.PW and osu.akatsuki.pw", "akatsuki.gg and osu.akatsuki.gg"},
		{"akatsuki.pwnd and akatsuki.gg/u/1", "akatsuki.pwnd and akatsuki.gg/u/1"},
	} {
		if got := WithoutOldDomain(test.text); got != test.want {
			t.Errorf("WithoutOldDomain(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestIsAtOldDomain(t *testing.T) {
	for address, want := range map[string]bool{
		"someone@akatsuki.pw":      true,
		"Someone@Akatsuki.PW ":     true,
		"someone@mail.akatsuki.pw": true,
		"someone@akatsuki.gg":      false,
		"someone@notakatsuki.pw":   false,
		"akatsuki.pw@example.com":  false,
	} {
		if got := IsAtOldDomain(address); got != want {
			t.Errorf("IsAtOldDomain(%q) = %v, want %v", address, got, want)
		}
	}
}
