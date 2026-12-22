package common

import "testing"

func TestUpdateQuerySkipsOnlyWhatIsNotGiven(t *testing.T) {
	name, icon := "米米", ""
	var show *bool
	q := new(UpdateQuery).Add("name", &name).Add("icon", &icon).Add("show", show)
	if got, want := q.Fields(), "name = ?, icon = ?"; got != want {
		t.Errorf("Fields() = %q, want %q", got, want)
	}
	if len(q.Parameters) != 2 {
		t.Errorf("Parameters = %v, want 2 of them", q.Parameters)
	}
}
