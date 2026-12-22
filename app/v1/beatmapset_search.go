package v1

import (
	"cmp"
	"database/sql"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/exp/slog"

	"github.com/jmoiron/sqlx"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

// What `beatmaps.ranked` and `beatmaps.bancho_ranked_status` can be, of those
// that the search finds.
const (
	statusRanked   = 2
	statusApproved = 3
	statusLoved    = 5
)

type nominator struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

type foundDifficulty struct {
	BeatmapID int    `json:"beatmap_id"`
	Name      string `json:"name"`
	// Stars is null if it isn't known yet.
	Stars  *float64 `json:"stars"`
	Status int      `json:"status"`
	// OsuStatus is null if it isn't known.
	OsuStatus *int `json:"osu_status"`
	BPM       int  `json:"bpm"`
	HitLength int  `json:"hit_length"`
	PlayCount int  `json:"play_count"`
}

type foundBeatmapset struct {
	ID     int    `json:"id"`
	Artist string `json:"artist"`
	Title  string `json:"title"`
	// Creator is empty if it isn't known.
	Creator string `json:"creator"`
	// NominatedBy is who last gave one of the difficulties a status that it
	// doesn't have on osu!. It's null if nobody did, or if their profile is hidden.
	NominatedBy *nominator `json:"nominated_by"`
	// NominatedAt can also be null because the time wasn't recorded.
	NominatedAt *time.Time `json:"nominated_at"`
	// Difficulties are those of the mode, from easy to hard, also those that
	// the text, the status or the stars don't fit.
	Difficulties []foundDifficulty `json:"difficulties"`
}

type beatmapsetSearchResponse struct {
	common.ResponseBase
	// Found is how many there are on all pages.
	Found       int               `json:"found"`
	Beatmapsets []foundBeatmapset `json:"beatmapsets"`
}

// searchedMap is a ranked, approved or loved beatmap.
type searchedMap struct {
	foundDifficulty
	mode int
	// text is its name in lower case.
	text       string
	nomination *nomination
}

// nomination is the last change of a beatmap's status, if the beatmap has that
// status only here.
type nomination struct {
	// id grows with time, also for those whose time wasn't recorded.
	id int
	at *time.Time
	by *nominator
}

type searchedSet struct {
	id                     int
	artist, title, creator string
	// text is what all difficulties can be found by, in lower case.
	text string
	maps []searchedMap
}

// searchedSets has every beatmapset that can be found. It's nil until they
// were loaded for the first time.
var searchedSets atomic.Pointer[[]searchedSet]

// LoadSearchedBeatmapsetsEvery reloads the beatmapsets that can be found every
// given amount of time. They're kept in memory, because the database has no
// index that finds a part of a name.
func LoadSearchedBeatmapsetsEvery(db *sqlx.DB, d time.Duration) {
	for {
		sets, err := loadSearchedSets(db)
		if err != nil {
			slog.Error("Loading the beatmapsets for the search failed", "error", err.Error())
			common.GenericError(err)
		} else {
			searchedSets.Store(&sets)
		}
		time.Sleep(d)
	}
}

type searchedMapRow struct {
	BeatmapID     int            `db:"beatmap_id"`
	BeatmapsetID  int            `db:"beatmapset_id"`
	SongName      string         `db:"song_name"`
	FileName      string         `db:"file_name"`
	Creator       sql.NullString `db:"bancho_creator_name"`
	Mode          int            `db:"mode"`
	Status        int            `db:"ranked"`
	OsuStatus     *int           `db:"bancho_ranked_status"`
	Stars         *float64       `db:"star_rating"`
	BPM           int            `db:"bpm"`
	HitLength     int            `db:"hit_length"`
	PlayCount     int            `db:"playcount"`
	ChangeID      *int           `db:"change_id"`
	ChangedAt     *time.Time     `db:"changed_at"`
	NominatorID   *int           `db:"nominator_id"`
	NominatorName *string        `db:"nominator_name"`
}

func loadSearchedSets(db *sqlx.DB) ([]searchedSet, error) {
	rows, err := db.Queryx(`
		SELECT beatmaps.beatmap_id, beatmaps.beatmapset_id, beatmaps.song_name,
			beatmaps.file_name, beatmaps.bancho_creator_name, beatmaps.mode,
			beatmaps.ranked, beatmaps.bancho_ranked_status, beatmaps.star_rating,
			beatmaps.bpm, beatmaps.hit_length, beatmaps.playcount,
			last_change.id AS change_id, last_change.created_at AS changed_at,
			users.id AS nominator_id, users.username AS nominator_name
		FROM beatmaps
		LEFT JOIN (
			SELECT beatmap_id, MAX(id) AS id
			FROM beatmap_status_changes
			GROUP BY beatmap_id
		) last_ids ON last_ids.beatmap_id = beatmaps.beatmap_id
		LEFT JOIN beatmap_status_changes last_change
			ON last_change.id = last_ids.id AND last_change.status = beatmaps.ranked
		LEFT JOIN users
			ON users.id = last_change.user_id AND users.privileges & 1 = 1
		WHERE beatmaps.ranked IN (2, 3, 5)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	sets := map[int]*searchedSet{}
	for rows.Next() {
		var row searchedMapRow
		if err := rows.StructScan(&row); err != nil {
			return nil, err
		}
		artist, title, difficulty := splitSongName(row.SongName, row.FileName)
		set, ok := sets[row.BeatmapsetID]
		if !ok {
			set = &searchedSet{
				id: row.BeatmapsetID, artist: artist, title: title, creator: row.Creator.String,
				text: strings.ToLower(artist + " " + title + " " + row.Creator.String),
			}
			sets[row.BeatmapsetID] = set
		}
		set.maps = append(set.maps, row.searchedMap(difficulty))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	found := make([]searchedSet, 0, len(sets))
	for _, set := range sets {
		slices.SortFunc(set.maps, func(a, b searchedMap) int {
			return cmp.Or(cmp.Compare(starsOrZero(a), starsOrZero(b)), cmp.Compare(a.BeatmapID, b.BeatmapID))
		})
		found = append(found, *set)
	}
	return found, nil
}

func (row searchedMapRow) searchedMap(name string) searchedMap {
	m := searchedMap{
		foundDifficulty: foundDifficulty{
			BeatmapID: row.BeatmapID, Name: name, Stars: row.Stars, Status: row.Status, OsuStatus: row.OsuStatus,
			BPM: row.BPM, HitLength: row.HitLength, PlayCount: row.PlayCount,
		},
		mode: row.Mode,
		text: strings.ToLower(name),
	}
	if row.ChangeID != nil && !hasStatusOnOsu(row.Status, row.OsuStatus) {
		m.nomination = &nomination{id: *row.ChangeID, at: row.ChangedAt}
		if row.NominatorID != nil && row.NominatorName != nil {
			m.nomination.by = &nominator{ID: *row.NominatorID, Username: *row.NominatorName}
		}
	}
	return m
}

func starsOrZero(m searchedMap) float64 {
	if m.Stars == nil {
		return 0
	}
	return *m.Stars
}

// hasStatusOnOsu returns whether a beatmap has the status on osu! that it has
// here. Approved is the same as ranked, except for its name.
func hasStatusOnOsu(status int, osuStatus *int) bool {
	return osuStatus != nil && withoutApproved(status) == withoutApproved(*osuStatus)
}

func withoutApproved(status int) int {
	if status == statusApproved {
		return statusRanked
	}
	return status
}

// isOnlyHere returns whether we gave a beatmap its status, and osu! didn't.
func (m searchedMap) isOnlyHere() bool {
	if m.OsuStatus == nil {
		return m.nomination != nil
	}
	return !hasStatusOnOsu(m.Status, m.OsuStatus)
}

// splitSongName returns the parts of "Artist - Title [Difficulty]". A title and
// a difficulty can have brackets too, so it looks where the name of the file,
// "Artist - Title (Creator) [Difficulty].osu", starts to differ. Some
// beatmaps have none. Then the last bracket decides.
func splitSongName(songName, fileName string) (artist, title, difficulty string) {
	end := 0
	for end < len(songName) && end < len(fileName) && songName[end] == fileName[end] {
		end++
	}
	if end == 0 || !strings.HasPrefix(songName[end:], "[") || !strings.HasPrefix(fileName[end:], "(") {
		end = strings.LastIndex(songName, " [") + 1
	}
	if end == 0 {
		end = len(songName)
	}
	difficulty = strings.TrimSuffix(strings.TrimPrefix(songName[end:], "["), "]")
	artist, title, ok := strings.Cut(strings.TrimSpace(songName[:end]), " - ")
	if !ok {
		return "", artist, difficulty
	}
	return artist, title, difficulty
}

type beatmapsetSort string

const (
	sortNewest beatmapsetSort = "newest"
	sortPlays  beatmapsetSort = "plays"
	sortStars  beatmapsetSort = "stars"
)

type beatmapsetSearch struct {
	// words all have to be in the names of the song, its creator or the difficulty.
	words []string
	mode  int
	// onlyHere leaves out those that have the same status on osu!.
	onlyHere bool
	// status is 0 for any.
	status             int
	minStars, maxStars float64
	sort               beatmapsetSort
}

type matchingSet struct {
	*searchedSet
	// order is what they're sorted by, highest first.
	order float64
}

func (s beatmapsetSearch) isShown(m searchedMap) bool {
	return m.mode == s.mode && (!s.onlyHere || m.isOnlyHere())
}

func (s beatmapsetSearch) fits(set *searchedSet, m searchedMap) bool {
	if s.status != 0 && withoutApproved(m.Status) != s.status {
		return false
	}
	if s.minStars > 0 || !math.IsInf(s.maxStars, 1) {
		if m.Stars == nil || *m.Stars < s.minStars || *m.Stars > s.maxStars {
			return false
		}
	}
	for _, word := range s.words {
		if !strings.Contains(set.text, word) && !strings.Contains(m.text, word) {
			return false
		}
	}
	return true
}

// find returns the sets with at least one difficulty that fits.
func (s beatmapsetSearch) find(sets []searchedSet) []matchingSet {
	found := []matchingSet{}
	for i := range sets {
		set := &sets[i]
		fits := false
		plays, lastNomination := 0, 0
		mostStars := 0.0
		for _, m := range set.maps {
			if !s.isShown(m) {
				continue
			}
			plays += m.PlayCount
			if m.nomination != nil {
				lastNomination = max(lastNomination, m.nomination.id)
			}
			if s.fits(set, m) {
				fits = true
				mostStars = max(mostStars, starsOrZero(m))
			}
		}
		if !fits {
			continue
		}
		match := matchingSet{searchedSet: set}
		switch {
		case s.sort == sortPlays:
			match.order = float64(plays)
		case s.sort == sortStars:
			match.order = mostStars
		case s.onlyHere:
			match.order = float64(lastNomination)
		}
		found = append(found, match)
	}
	// Newer sets have higher ids. That's also the only thing that says how new
	// those are that osu! ranked or loved.
	slices.SortFunc(found, func(a, b matchingSet) int {
		return cmp.Or(cmp.Compare(b.order, a.order), cmp.Compare(b.id, a.id))
	})
	return found
}

func (s beatmapsetSearch) response(set *searchedSet) foundBeatmapset {
	r := foundBeatmapset{
		ID: set.id, Artist: set.artist, Title: set.title, Creator: set.creator,
		Difficulties: []foundDifficulty{},
	}
	var last *nomination
	for _, m := range set.maps {
		if !s.isShown(m) {
			continue
		}
		r.Difficulties = append(r.Difficulties, m.foundDifficulty)
		if m.nomination != nil && (last == nil || m.nomination.id > last.id) {
			last = m.nomination
		}
	}
	if last != nil {
		r.NominatedBy, r.NominatedAt = last.by, last.at
	}
	return r
}

const (
	mostSetsPerPage = 50
	// lastPage keeps the numbers small enough to calculate with.
	lastPage = 1_000_000
	// longestSearch is more than what the longest names need.
	longestSearch = 300
)

func beatmapsetSearchFromQuery(query func(string) string) (beatmapsetSearch, common.CodeMessager) {
	s := beatmapsetSearch{
		words:    strings.Fields(strings.ToLower(query("q"))),
		onlyHere: query("only_akatsuki") == "1",
		maxStars: math.Inf(1),
		sort:     sortNewest,
	}
	if len(query("q")) > longestSearch {
		return s, common.Refuse(400, "search_too_long", "The search is too long.")
	}
	if mode := query("mode"); mode != "" {
		var err error
		if s.mode, err = strconv.Atoi(mode); err != nil || s.mode < 0 || s.mode > 3 {
			return s, common.Refuse(400, "wrong_mode", "The mode has to be from 0 to 3.")
		}
	}
	switch status := query("status"); status {
	case "":
	case "ranked":
		s.status = statusRanked
	case "loved":
		s.status = statusLoved
	default:
		return s, common.Refuse(400, "wrong_status", "The status has to be ranked or loved.")
	}
	for name, stars := range map[string]*float64{"min_stars": &s.minStars, "max_stars": &s.maxStars} {
		if query(name) == "" {
			continue
		}
		var err error
		if *stars, err = strconv.ParseFloat(query(name), 64); err != nil || math.IsNaN(*stars) {
			return s, common.Refuse(400, "wrong_stars", "The stars have to be numbers.")
		}
	}
	if order := beatmapsetSort(query("sort")); order != "" {
		if order != sortNewest && order != sortPlays && order != sortStars {
			return s, common.Refuse(400, "wrong_sort", "They can be sorted by newest, plays or stars.")
		}
		s.sort = order
	}
	return s, nil
}

// BeatmapsetSearchGET returns the beatmapsets with ranked or loved
// difficulties that fit what somebody is looking for. A nomination can take as
// long to appear as the time between reloads.
func BeatmapsetSearchGET(md common.MethodData) common.CodeMessager {
	search, refusal := beatmapsetSearchFromQuery(md.Query)
	if refusal != nil {
		return refusal
	}
	sets := searchedSets.Load()
	if sets == nil {
		return common.Refuse(503, "not_ready", "The search has just started. Try again in a few seconds.")
	}

	found := search.find(*sets)
	page := min(max(common.Int(md.Query("p")), 1), lastPage)
	length := common.Int(md.Query("l"))
	if length < 1 || length > mostSetsPerPage {
		length = mostSetsPerPage
	}
	start := min((page-1)*length, len(found))
	end := min(start+length, len(found))

	resp := beatmapsetSearchResponse{
		ResponseBase: common.ResponseBase{Code: 200},
		Found:        len(found),
		Beatmapsets:  make([]foundBeatmapset, 0, end-start),
	}
	for _, set := range found[start:end] {
		resp.Beatmapsets = append(resp.Beatmapsets, search.response(set.searchedSet))
	}
	return resp
}
