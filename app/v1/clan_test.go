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
