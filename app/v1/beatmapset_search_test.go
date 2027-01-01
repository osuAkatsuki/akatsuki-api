package v1

import (
	"slices"
	"strings"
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
		// The name of the file can't have some characters.
		{"Ne;on - What? [Cut: 2] [Time to [Exit]]", "Ne;on - What [Cut 2] (Someone) [Time to [Exit]].osu", "Ne;on", "What? [Cut: 2]", "Time to [Exit]"},
		{"A - B? [<3 [x]]", "A - B (C) [3 [x]].osu", "A", "B?", "<3 [x]"},
		{"A - B [C]", "A - B", "A", "B", "C"},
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

func searchFor(t *testing.T, query map[string]string) beatmapsetSearch {
	t.Helper()
	search, refusal := beatmapsetSearchFromQuery(1001, func(name string) string { return query[name] })
	if refusal != nil {
		t.Fatalf("%v was refused with %v", query, refusal)
	}
	return search
}

func TestBeatmapsetSearchLooksForEveryWord(t *testing.T) {
	for _, test := range []struct {
		text string
		want [6]string
	}{
		{"", [6]string{"%", "%", "%", "%", "%", "%"}},
		{"  jump   pack ", [6]string{"%jump%", "%pack%", "%", "%", "%", "%"}},
		{"a b c d e f g", [6]string{"%a%", "%b%", "%c%", "%d%", "%e%", "%f g%"}},
		// What LIKE would take for anything else than the character itself
		{`100% _ \`, [6]string{`%100\%%`, `%\_%`, `%\\%`, "%", "%", "%"}},
	} {
		s := searchFor(t, map[string]string{"q": test.text})
		if got := [6]string{s.Word1, s.Word2, s.Word3, s.Word4, s.Word5, s.Word6}; got != test.want {
			t.Errorf("%q looks for %q, want %q", test.text, got, test.want)
		}
	}
}

func TestBeatmapsetSearchFindsUnknownStarsOnlyWithoutARange(t *testing.T) {
	if !searchFor(t, nil).AnyStars {
		t.Error("beatmaps whose stars aren't known are left out without a range")
	}
	if searchFor(t, map[string]string{"max_stars": "5"}).AnyStars {
		t.Error("beatmaps whose stars aren't known are found with a range")
	}
}

func TestBeatmapsetSearchPages(t *testing.T) {
	for _, test := range []struct {
		page, length               string
		wantedOffset, wantedLength int
	}{
		{"", "", 0, mostSetsPerPage},
		{"3", "24", 48, 24},
		{"-1", "24", 0, 24},
		{"2", "5000", mostSetsPerPage, mostSetsPerPage},
	} {
		s := searchFor(t, map[string]string{"p": test.page, "l": test.length})
		if s.Offset != test.wantedOffset || s.Length != test.wantedLength {
			t.Errorf("page %q of %q starts at %d and has %d", test.page, test.length, s.Offset, s.Length)
		}
	}
	if s := searchFor(t, map[string]string{"p": "9223372036854775807"}); s.Offset < 0 {
		t.Errorf("a huge page starts at %d", s.Offset)
	}
}

func TestFoundSetShowsWhoNominatedItsPick(t *testing.T) {
	rows := []difficultyRow{
		{BeatmapID: 12, SongName: "xi - Second [Easy]", nomination: nomination{
			NominatorID: pointer(7), NominatorName: pointer("gxsty")}},
		{BeatmapID: 11, SongName: "xi - First [Hard]", nomination: nomination{
			NominatorID: pointer(8), NominatorName: pointer("daph")}},
		{BeatmapID: 13, SongName: "xi - Third [Hidden]"},
	}
	for _, test := range []struct {
		name   string
		picked int
		want   string
	}{
		{"who nominated it, though another one was later", 11, "daph"},
		{"who nominated the other one", 12, "gxsty"},
		{"nobody if the profile is hidden", 13, ""},
	} {
		got := foundSet{pick: pick{BeatmapID: test.picked}}.with(rows)
		name := ""
		if got.NominatedBy != nil {
			name = got.NominatedBy.Username
		}
		if name != test.want {
			t.Errorf("%s: nominated by %q, want %q", test.name, name, test.want)
		}
		if got.Title != "First" || len(got.Difficulties) != len(rows) {
			t.Errorf("%s: %q with %d difficulties", test.name, got.Title, len(got.Difficulties))
		}
	}
}

func TestBeatmapsetSearchTakesTags(t *testing.T) {
	s := searchFor(t, map[string]string{"tags": "15,34", "sort": "match"})
	if got := [3]int{s.Tag1, s.Tag2, s.Tag3}; got != [3]int{15, 34, 0} || s.Sort != "match" {
		t.Errorf("looks for the tags %v, sorted by %s", got, s.Sort)
	}
	s = searchFor(t, map[string]string{"tags": "15,15,34"})
	if got := [3]int{s.Tag1, s.Tag2, s.Tag3}; got != [3]int{15, 34, 0} || s.TagCount != 2 {
		t.Errorf("a repeated tag: looks for %d tags, %v", s.TagCount, got)
	}
}

// A query that's meant for other searches would ignore the tags or the text, or
// sort by something else.
func TestBeatmapsetSearchStartsWithWhatFindsTheSetsFastest(t *testing.T) {
	for _, test := range []struct {
		name  string
		query map[string]string
		want  []string
	}{
		{"nothing", nil, []string{farmedSetsQuery}},
		{"pp and mods", map[string]string{"sort": "pp", "mods": "64"}, []string{farmedSetsQuery}},
		{"newest", map[string]string{"sort": "newest", "mods": "8"}, []string{newestSetsQuery, matchingSetsQuery}},
		{"loved", map[string]string{"status": "loved"}, []string{newestSetsQuery, matchingSetsQuery}},
		{"plays", map[string]string{"sort": "plays", "only_akatsuki": "1"}, []string{mostPlayedSetsQuery, matchingSetsQuery}},
		{"last nominated", map[string]string{"sort": "newest", "only_akatsuki": "1"}, []string{matchingSetsQuery}},
		{"a text", map[string]string{"q": "night"}, []string{farmedSetsQuery, matchingSetsQuery}},
		{"a text, by pp", map[string]string{"q": "night", "sort": "pp"}, []string{matchingSetsQuery}},
		{"a text, by plays", map[string]string{"q": "night", "sort": "plays"}, []string{mostPlayedSetsQuery, matchingSetsQuery}},
		{"a text, newest", map[string]string{"q": "night", "sort": "newest"}, []string{newestSetsQuery, matchingSetsQuery}},
		{"a text, last nominated", map[string]string{"q": "night", "sort": "newest", "only_akatsuki": "1"}, []string{matchingSetsQuery}},
		{"best match", map[string]string{"tags": "15", "sort": "match"}, []string{taggedSetsQuery}},
		{"a tag, by plays", map[string]string{"tags": "15", "sort": "plays"}, []string{taggedSetsQuery}},
		{"a tag and a text", map[string]string{"tags": "15", "q": "night", "sort": "newest"}, []string{taggedSetsQuery}},
	} {
		if !slices.Equal(searchFor(t, test.query).setsQueries(), test.want) {
			t.Errorf("%s starts with something else", test.name)
		}
	}
}

// The queries are written out in full, so a filter that's added to one has to be
// added to all. Otherwise it's ignored in some searches, or the picked difficulty
// doesn't fit.
func TestEveryBeatmapsetSearchQueryHasEveryFilter(t *testing.T) {
	filters := []string{
		":mode", ":loved", ":playstyle", ":usual_mods", ":mods", ":any_pp", ":min_pp", ":max_pp",
		":any_stars", ":min_stars", ":max_stars", ":min_length", ":max_length", ":min_bpm", ":max_bpm",
		":key_count", ":only_here", ":not_played_by",
	}
	words := []string{":word_1", ":word_2", ":word_3", ":word_4", ":word_5", ":word_6"}
	tags := []string{":tag_1", ":tag_2", ":tag_3", ":tag_count"}
	for name, test := range map[string]struct {
		query   string
		filters [][]string
	}{
		"newest":      {newestSetsQuery, [][]string{filters, words}},
		"most played": {mostPlayedSetsQuery, [][]string{filters, words}},
		"farmed":      {farmedSetsQuery, [][]string{filters, words}},
		"matching":    {matchingSetsQuery, [][]string{filters, words}},
		"tagged":      {taggedSetsQuery, [][]string{filters, words, tags}},
		"picks":       {picksQuery, [][]string{filters, words, tags}},
	} {
		for _, filter := range slices.Concat(test.filters...) {
			if !strings.Contains(test.query, filter) {
				t.Errorf("the query for %s ignores %s", name, filter)
			}
		}
	}
}

// If a query spells the condition differently, it isn't replaced, and searches
// with mods get slow.
func TestEveryBeatmapsetSearchQueryOnlyReadsTheModsItNeeds(t *testing.T) {
	for name, query := range map[string]string{
		"newest": newestSetsQuery, "most played": mostPlayedSetsQuery, "farmed": farmedSetsQuery,
		"matching": matchingSetsQuery, "tagged": taggedSetsQuery, "picks": picksQuery,
	} {
		usual := beatmapsetSearch{UsualMods: true}.withoutOtherMods(query)
		if strings.Contains(usual, ":mods") || !strings.Contains(usual, "beatmap_pp.is_usual = 1") {
			t.Errorf("the query for %s with the usual mods also reads others", name)
		}
		chosen := beatmapsetSearch{}.withoutOtherMods(query)
		if strings.Contains(chosen, "is_usual") || !strings.Contains(chosen, "beatmap_pp.mods = :mods") {
			t.Errorf("the query for %s with chosen mods also reads the usual ones", name)
		}
	}
}

func TestBeatmapsetSearchIsRememberedWithoutSecrets(t *testing.T) {
	key := searchFor(t, map[string]string{"mode": "3"}).cacheKey()
	if key == "" || key == searchFor(t, map[string]string{"mode": "1"}).cacheKey() {
		t.Errorf("another search has the same key: %q", key)
	}
	if other := searchFor(t, map[string]string{"mode": "3", "k": "secret", "x": "1"}).cacheKey(); other != key {
		t.Errorf("something else in the address changes the key: %q", other)
	}
	for name, value := range map[string]string{"q": "xi", "not_played": "1"} {
		if key := searchFor(t, map[string]string{name: value}).cacheKey(); key != "" {
			t.Errorf("%s=%s is remembered as %q", name, value, key)
		}
	}
}

func TestBeatmapsetSearchRefuses(t *testing.T) {
	for name, value := range map[string]string{
		"mode": "4", "status": "pending", "sort": "random", "min_stars": "many", "max_stars": "NaN",
		"q": strings.Repeat("a", longestSearch+1), "playstyle": "3", "mods": "DT", "min_pp": "Inf",
		"tags": "1,2,3,4",
	} {
		_, refusal := beatmapsetSearchFromQuery(1001, func(asked string) string {
			if asked == name {
				return value
			}
			return ""
		})
		if refusal == nil {
			t.Errorf("%s=%s was accepted", name, value)
		}
	}
	for _, query := range []map[string]string{
		{"tags": "tech"}, {"tags": "0"}, {"sort": "match"}, {"status": "loved", "sort": "pp"},
		{"mode": "3", "keys": "0"}, {"mode": "3", "keys": "19"}, {"mode": "3", "keys": "4K"}, {"mode": "0", "keys": "4"},
	} {
		if _, refusal := beatmapsetSearchFromQuery(0, func(name string) string { return query[name] }); refusal == nil {
			t.Errorf("%v was accepted", query)
		}
	}
}
