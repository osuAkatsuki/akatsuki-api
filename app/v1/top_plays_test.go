package v1

import "testing"

func TestAreMods(t *testing.T) {
	const (
		hidden      = 1 << 3
		hardRock    = 1 << 4
		suddenDeath = 1 << 5
		doubleTime  = 1 << 6
		relax       = 1 << 7
		nightcore   = 1 << 9
		perfect     = 1 << 14
		mirror      = 1 << 30
	)
	cases := []struct {
		name       string
		bits, mods int
		want       bool
	}{
		{"the same", hidden | doubleTime, hidden | doubleTime, true},
		{"one more", hidden | doubleTime | hardRock, hidden | doubleTime, false},
		{"one less", hidden, hidden | doubleTime, false},
		{"Nightcore is Double Time", hidden | doubleTime | nightcore, hidden | doubleTime, true},
		{"Relax doesn't matter", relax | hidden, hidden, true},
		{"Perfect doesn't matter", perfect | suddenDeath, 0, true},
		{"Perfect with others", hidden | hardRock | perfect | suddenDeath, hidden | hardRock, true},
		{"Mirror doesn't matter", hidden | mirror, hidden, true},
		{"none", 0, 0, true},
		{"none, but it has one", relax | hidden, 0, false},
	}
	for _, c := range cases {
		if got := areMods(c.bits, c.mods); got != c.want {
			t.Errorf("%s: areMods(%d, %d) = %t, want %t", c.name, c.bits, c.mods, got, c.want)
		}
	}
}

func TestTopPlaysKind(t *testing.T) {
	cases := []struct {
		mode, rx int
		want     playsKind
		ok       bool
	}{
		{0, 0, playsKind{"scores", 0}, true},
		{3, 0, playsKind{"scores", 3}, true},
		{2, 1, playsKind{"scores_relax", 2}, true},
		{0, 2, playsKind{"scores_ap", 0}, true},
		{3, 1, playsKind{}, false},
		{1, 2, playsKind{}, false},
		{-1, 0, playsKind{}, false},
		{4, 0, playsKind{}, false},
		{0, 3, playsKind{}, false},
	}
	for _, c := range cases {
		if got, ok := topPlaysKind(c.mode, c.rx); got != c.want || ok != c.ok {
			t.Errorf("topPlaysKind(%d, %d) = %v, %t, want %v, %t", c.mode, c.rx, got, ok, c.want, c.ok)
		}
	}
}
