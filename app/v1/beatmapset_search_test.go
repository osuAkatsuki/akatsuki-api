package v1

import (
	"slices"
	"testing"
)

func TestSplitSongName(t *testing.T) {
	for _, test := range []struct{ songName, fileName, artist, title, difficulty string }{
		{"xi - Blue Zenith [FOUR DIMENSIONS]", "xi - Blue Zenith (Asphyxia) [FOUR DIMENSIONS].osu", "xi", "Blue Zenith", "FOUR DIMENSIONS"},
		// Brackets in the title, and in the name of the difficulty
		{"Skorde - TUCA DONKA [Phonk] [Hard]", "Skorde - TUCA DONKA [Phonk] (Godfrey) [Hard].osu", "Skorde", "TUCA DONKA [Phonk]", "Hard"},
		{"A - B [Extra [2x]]", "A - B (C) [Extra [2x]].osu", "A", "B", "Extra [2x]"},
		// The title ends like the name of the file goes on.
		{"NAOKI - BLUE IMPULSE (for EXTREME) [Standard]", "NAOKI - BLUE IMPULSE (for EXTREME) (Sky) [Standard].osu", "NAOKI", "BLUE IMPULSE (for EXTREME)", "Standard"},
		{"A - B - C [D]", "A - B - C (E) [D].osu", "A", "B - C", "D"},
		// Without the name of the file, or with one that's written differently
		{"ESTi - Ray [Style]", "", "ESTi", "Ray", "Style"},
		{"Ruff (CV Jim) - FETCH! [2017]", "Ruff (CV: Jim) - FETCH! (Clarity) [2017].osu", "Ruff (CV Jim)", "FETCH!", "2017"},
		{"nothing of that", "", "", "nothing of that", ""},
		{"", "", "", "", ""},
	} {
		artist, title, difficulty := splitSongName(test.songName, test.fileName)
		if artist != test.artist || title != test.title || difficulty != test.difficulty {
			t.Errorf("splitSongName(%q) = %q, %q, %q", test.songName, artist, title, difficulty)
		}
	}
}

func pointer[T any](value T) *T { return &value }

// setsToFind returns four sets, of which osu! only gave 4 the same status.
func setsToFind() []searchedSet {
	return []searchedSet{
		{id: 1, title: "Practice", text: "various artists practice kailler", maps: []searchedMap{
			{foundDifficulty: foundDifficulty{Name: "Jumps", Stars: pointer(5.5), Status: 2, OsuStatus: pointer(0), PlayCount: 10}, text: "jumps",
				nomination: &nomination{id: 90, by: &nominator{ID: 7, Username: "gxsty"}}},
			{foundDifficulty: foundDifficulty{Name: "Streams", Stars: pointer(8.0), Status: 5, OsuStatus: pointer(0), PlayCount: 5}, text: "streams",
				nomination: &nomination{id: 80, by: &nominator{ID: 8, Username: "daph"}}},
		}},
		{id: 2, title: "Loved there", text: "somebody loved there", maps: []searchedMap{
			{foundDifficulty: foundDifficulty{Name: "A", Stars: pointer(7.0), Status: 2, OsuStatus: pointer(5), PlayCount: 99}, text: "a",
				nomination: &nomination{id: 85}},
		}},
		{id: 3, title: "Unknown", text: "unknown", maps: []searchedMap{
			{foundDifficulty: foundDifficulty{Name: "Nominated", Status: 5}, text: "nominated", nomination: &nomination{id: 5}},
			{foundDifficulty: foundDifficulty{Name: "Never nominated", Status: 5}, text: "never nominated"},
		}},
		{id: 4, title: "Official", text: "official", maps: []searchedMap{
			{foundDifficulty: foundDifficulty{Name: "B", Stars: pointer(6.0), Status: 3, OsuStatus: pointer(2), PlayCount: 50}, text: "b"},
			{foundDifficulty: foundDifficulty{Name: "Taiko", Stars: pointer(3.0), Status: 2, OsuStatus: pointer(2)}, text: "taiko", mode: 1},
		}},
	}
}

func TestBeatmapsetSearch(t *testing.T) {
	sets := setsToFind()
	for _, test := range []struct {
		name  string
		query map[string]string
		want  []int
	}{
		{"everything, newest set first", nil, []int{4, 3, 2, 1}},
		{"only here, last nomination first", map[string]string{"only_akatsuki": "1"}, []int{1, 2, 3}},
		{"another mode", map[string]string{"mode": "1"}, []int{4}},
		{"another mode, only here", map[string]string{"mode": "1", "only_akatsuki": "1"}, nil},
		{"by plays of all difficulties", map[string]string{"sort": "plays"}, []int{2, 4, 1, 3}},
		{"by stars", map[string]string{"sort": "stars"}, []int{1, 2, 4, 3}},
		{"by stars of those that fit", map[string]string{"sort": "stars", "max_stars": "7.5"}, []int{2, 4, 1}},
		{"approved is ranked", map[string]string{"status": "ranked"}, []int{4, 2, 1}},
		{"loved", map[string]string{"status": "loved"}, []int{3, 1}},
		{"stars, without those that aren't known", map[string]string{"min_stars": "5.5", "max_stars": "6"}, []int{4, 1}},
		{"one difficulty has to fit everything", map[string]string{"status": "loved", "max_stars": "6"}, nil},
		{"words of the set and a difficulty, in any order", map[string]string{"q": " STREAMS kailler "}, []int{1}},
		{"words of two difficulties", map[string]string{"q": "streams jumps"}, nil},
	} {
		search, refusal := beatmapsetSearchFromQuery(func(name string) string { return test.query[name] })
		if refusal != nil {
			t.Errorf("%s: refused with %v", test.name, refusal)
			continue
		}
		var got []int
		for _, set := range search.find(sets) {
			got = append(got, set.id)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: found %v, want %v", test.name, got, test.want)
		}
	}
}

func TestBeatmapsetSearchShowsTheLastNomination(t *testing.T) {
	sets := setsToFind()
	got := beatmapsetSearch{status: statusLoved}.response(&sets[0])
	if got.NominatedBy == nil || got.NominatedBy.Username != "gxsty" {
		t.Errorf("nominated by %v, want gxsty", got.NominatedBy)
	}
	if len(got.Difficulties) != 2 {
		t.Errorf("%d difficulties, want both", len(got.Difficulties))
	}
	if got := (beatmapsetSearch{}).response(&sets[3]); got.NominatedBy != nil {
		t.Errorf("nominated by %v, want nobody", got.NominatedBy)
	}
}

func TestBeatmapsetSearchRefuses(t *testing.T) {
	for name, value := range map[string]string{
		"mode": "4", "status": "pending", "sort": "random", "min_stars": "many", "max_stars": "NaN",
	} {
		_, refusal := beatmapsetSearchFromQuery(func(asked string) string {
			if asked == name {
				return value
			}
			return ""
		})
		if refusal == nil {
			t.Errorf("%s=%s was accepted", name, value)
		}
	}
}
