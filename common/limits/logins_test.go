package limits

import "testing"

// The game server and the score server have the same test with the same values.
func TestSharedWithTheOtherServices(t *testing.T) {
	for address, want := range map[string]string{
		"1.2.3.4":                "1.2.3.4",
		"::ffff:1.2.3.4":         "1.2.3.4",
		"2001:db8:1:2:3:4:5:6":   "2001:db8:1:2::/64",
		"2001:db8:0:0:ffff::abc": "2001:db8::/64",
	} {
		if got := network(address); got != want {
			t.Errorf("network(%q) = %q, want %q", address, got, want)
		}
	}
	if got, want := accountName(1001, "some_player"), "1001"; got != want {
		t.Errorf("accountName = %q, want %q", got, want)
	}
	if got, want := accountName(0, "nobody"), "unknown:6e854442cd2a940c"; got != want {
		t.Errorf("accountName = %q, want %q", got, want)
	}
	if got, want := fingerprint("1001", "5f4dcc3b5aa765d61d8327deb882cf99"), "ab5fdef78791e415"; got != want {
		t.Errorf("fingerprint = %q, want %q", got, want)
	}
}

// The game server, the score server, the admin panel and performance-service have the same test with the same values.
func TestIsFull(t *testing.T) {
	for _, test := range []struct {
		count, limit int64
		isNew, full  bool
	}{
		{9, 10, true, false},
		{9, 10, false, false},
		{10, 10, true, false},
		{10, 10, false, true},
		{11, 10, true, true},
	} {
		if got := isFull(test.count, test.limit, test.isNew); got != test.full {
			t.Errorf("isFull(%d, %d, %v) = %v, want %v", test.count, test.limit, test.isNew, got, test.full)
		}
	}
}
