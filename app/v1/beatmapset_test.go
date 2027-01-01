package v1

import (
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// beatmapsService answers with these, by path, and remembers what it was asked for.
type beatmapsService struct {
	answers map[string]string
	asked   []string
}

func (s *beatmapsService) RoundTrip(r *http.Request) (*http.Response, error) {
	path := r.URL.Path[strings.Index(r.URL.Path, "public/api/")+len("public/api/"):]
	s.asked = append(s.asked, path)
	answer, found := s.answers[path]
	status := http.StatusOK
	if !found {
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(answer))}, nil
}

func TestFindBeatmapset(t *testing.T) {
	answers := map[string]string{
		"b/11": `{"BeatmapID": 11, "ParentSetID": 1}`,
		"b/12": `{"BeatmapID": 12, "ParentSetID": 2}`,
		"s/1":  `{"SetID": 1, "ChildrenBeatmaps": [{"BeatmapID": 10}, {"BeatmapID": 11}]}`,
	}
	defer func(before http.RoundTripper) { outsideServices.Transport = before }(outsideServices.Transport)
	for _, test := range []struct {
		name                  string
		beatmapID, savedSetID int
		set                   int
		asked                 []string
	}{
		{"in a set that's known", 11, 1, 1, []string{"s/1"}},
		{"not saved yet", 11, 0, 1, []string{"b/11", "s/1"}},
		{"saved with a set that's gone", 11, 9, 1, []string{"s/9", "b/11", "s/1"}},
		{"saved with a set that no longer has it", 13, 1, 0, []string{"s/1", "b/13"}},
		{"in a set that osu! doesn't have", 12, 0, 0, []string{"b/12", "s/2"}},
		{"not on osu!", 13, 0, 0, []string{"b/13"}},
	} {
		service := &beatmapsService{answers: answers}
		outsideServices.Transport = service
		set, err := findBeatmapset(test.beatmapID, test.savedSetID)
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		found := 0
		if set != nil {
			found = set.SetID
		}
		if found != test.set {
			t.Errorf("%s: found set %d, want %d", test.name, found, test.set)
		}
		if !reflect.DeepEqual(service.asked, test.asked) {
			t.Errorf("%s: asked for %v", test.name, service.asked)
		}
	}
}

func TestSetDifficultyHasItsStatuses(t *testing.T) {
	beatmap := serviceBeatmap{BeatmapID: 11, FileMD5: "new"}
	ours := savedBeatmap{MD5: "new", PlayCount: 9, PassCount: 4, Status: 5, OsuStatus: -1, nomination: nomination{
		NominatorID: pointer(7), NominatorName: pointer("gxsty")}}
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
