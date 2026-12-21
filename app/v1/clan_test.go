package v1

import "testing"

func TestMayChangeTag(t *testing.T) {
	for _, test := range []struct {
		current, wanted string
		allowed         bool
	}{
		{"OLD", "NEW", true},
		{"OLD", "[a-b] c", true},
		{"OLD", "", false},
		{"OLD", "TOOLONGTAG", false},
		{"OLD", "a|b", false},
		{"OLD", "a\nb", false},
		{"OLD", "☆", false},
		{"☆", "☆", true},
	} {
		if got := mayChangeTag(test.current, test.wanted); got != test.allowed {
			t.Errorf("mayChangeTag(%q, %q) = %v, want %v", test.current, test.wanted, got, test.allowed)
		}
	}
}

func TestClanBoardOf(t *testing.T) {
	for _, test := range []struct {
		m, rx string
		want  clanBoard
		ok    bool
	}{
		{"", "", clanBoard{0, 0, "scores", "ripple:leaderboard:std"}, true},
		{"3", "0", clanBoard{3, 3, "scores", "ripple:leaderboard:mania"}, true},
		{"1", "1", clanBoard{5, 1, "scores_relax", "ripple:relaxboard:taiko"}, true},
		{"0", "2", clanBoard{8, 0, "scores_ap", "ripple:autoboard:std"}, true},
		{"4", "0", clanBoard{}, false},
		{"-1", "0", clanBoard{}, false},
		{"0", "3", clanBoard{}, false},
		{"0", "-1", clanBoard{}, false},
	} {
		if got, ok := clanBoardOf(test.m, test.rx); got != test.want || ok != test.ok {
			t.Errorf("clanBoardOf(%q, %q) = %v, %v, want %v, %v", test.m, test.rx, got, ok, test.want, test.ok)
		}
	}
}
