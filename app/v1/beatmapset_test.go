package v1

import "testing"

func TestSetDifficultyHasItsStatuses(t *testing.T) {
	beatmap := serviceBeatmap{BeatmapID: 11, FileMD5: "new"}
	ours := savedBeatmap{MD5: "new", PlayCount: 9, PassCount: 4, Status: 5, OsuStatus: -1, nomination: nomination{
		ChangeID: pointer(90), NominatorID: pointer(7), NominatorName: pointer("gxsty")}}
	older := ours
	older.MD5 = "old"
	for _, test := range []struct {
		name                     string
		saved                    *savedBeatmap
		status, osuStatus, plays int
		nominated                bool
	}{
		{"saved", &ours, 5, -1, 9, true},
		{"saved as an older version", &older, 5, -1, 0, true},
		{"not saved yet", nil, 2, 2, 0, false},
	} {
		d := newSetDifficulty(beatmap, test.saved, statusFromOsu(1))
		if d.Status != test.status || d.OsuStatus != test.osuStatus || d.PlayCount != test.plays {
			t.Errorf("%s: status %d, on osu! %d, with %d plays", test.name, d.Status, d.OsuStatus, d.PlayCount)
		}
		if (d.NominatedBy != nil) != test.nominated {
			t.Errorf("%s: nominated by %v", test.name, d.NominatedBy)
		}
	}
}

func TestStatusFromOsu(t *testing.T) {
	for status, want := range map[int]int{-2: 0, -1: 0, 0: 0, 1: 2, 2: 3, 3: 4, 4: 5} {
		if got := statusFromOsu(status); got != want {
			t.Errorf("osu!'s %d is %d, want %d", status, got, want)
		}
	}
}
