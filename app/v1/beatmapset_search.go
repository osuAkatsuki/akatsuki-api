package v1

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/osuAkatsuki/akatsuki-api/common"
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
	// PlayCount is of the difficulties that fit.
	PlayCount int `json:"play_count"`
	// NominatedBy is who last gave one of the difficulties a status that it
	// doesn't have on osu!, one that fits if only those are searched for. It's
	// null if nobody did, or if their profile is hidden.
	NominatedBy *nominator `json:"nominated_by"`
	// NominatedAt can also be null because the time wasn't recorded.
	NominatedAt *time.Time `json:"nominated_at"`
	// Difficulties are those of the mode, from easy to hard, also those that
	// the text, the status or the stars don't fit.
	Difficulties []foundDifficulty `json:"difficulties"`
}

type beatmapsetSearchResponse struct {
	common.ResponseBase
	// Found is how many there are on all pages. It's 0 for a page after the last one.
	Found       int               `json:"found"`
	Beatmapsets []foundBeatmapset `json:"beatmapsets"`
}

const (
	mostSetsPerPage = 50
	// lastPage keeps the numbers small enough to calculate with.
	lastPage = 1_000_000
	// longestSearch is more than what the longest names need.
	longestSearch = 300
)

// beatmapsetSearch has the values of the query below.
type beatmapsetSearch struct {
	Mode int `db:"mode"`
	// OnlyHere leaves out those that have the same status on osu!.
	OnlyHere bool `db:"only_here"`
	// Status is 0 for any.
	Status int `db:"status"`
	// AnyStars also finds those whose stars aren't known.
	AnyStars bool    `db:"any_stars"`
	MinStars float64 `db:"min_stars"`
	MaxStars float64 `db:"max_stars"`
	// Each word has to be in the names of the song, its creator or the
	// difficulty. The last pattern has all words after the fifth.
	Word1 string `db:"word_1"`
	Word2 string `db:"word_2"`
	Word3 string `db:"word_3"`
	Word4 string `db:"word_4"`
	Word5 string `db:"word_5"`
	Word6 string `db:"word_6"`
	// Sort is newest, plays or stars.
	Sort   string `db:"sort"`
	Offset int    `db:"offset"`
	Length int    `db:"length"`
}

// searchQuery finds the sets with a difficulty that fits everything. The index
// has all that it reads of `beatmaps`, because reading the rows would take
// seconds. The time limit, in milliseconds, keeps a search from slowing down
// the game. Approved is the same as ranked, except for its name.
//
// Newer sets have higher ids. That's also the only thing that says how new
// those are that osu! ranked or loved.
const searchQuery = `
	SELECT /*+ MAX_EXECUTION_TIME(3000) */
		beatmaps.beatmapset_id,
		SUM(beatmaps.playcount) AS play_count,
		MAX(last_change.id) AS change_id,
		COUNT(*) OVER () AS found
	FROM beatmaps FORCE INDEX (beatmaps_idx_search)
	LEFT JOIN beatmap_status_changes last_change
		ON :only_here
		AND last_change.id = (
			SELECT MAX(id) FROM beatmap_status_changes
			WHERE beatmap_id = beatmaps.beatmap_id
		)
		AND last_change.status = beatmaps.ranked
	WHERE beatmaps.mode = :mode
		AND beatmaps.ranked IN (2, 3, 5)
		AND (
			:status = 0
			OR beatmaps.ranked = :status
			OR (:status = 2 AND beatmaps.ranked = 3)
		)
		AND (:any_stars OR beatmaps.star_rating BETWEEN :min_stars AND :max_stars)
		AND beatmaps.search_text LIKE :word_1
		AND beatmaps.search_text LIKE :word_2
		AND beatmaps.search_text LIKE :word_3
		AND beatmaps.search_text LIKE :word_4
		AND beatmaps.search_text LIKE :word_5
		AND beatmaps.search_text LIKE :word_6
		AND (
			NOT :only_here
			OR IF(beatmaps.ranked = 3, 2, beatmaps.ranked)
				<> IF(beatmaps.bancho_ranked_status = 3, 2, beatmaps.bancho_ranked_status)
			-- Nobody knows what it is on osu!, but one of our nominators gave it this one.
			OR (beatmaps.bancho_ranked_status IS NULL AND last_change.id IS NOT NULL)
		)
	GROUP BY beatmaps.beatmapset_id
	ORDER BY
		CASE :sort
			WHEN 'plays' THEN SUM(beatmaps.playcount)
			WHEN 'stars' THEN MAX(beatmaps.star_rating)
			ELSE MAX(last_change.id)
		END DESC,
		beatmaps.beatmapset_id DESC
	LIMIT :offset, :length`

type foundSet struct {
	ID        int  `db:"beatmapset_id"`
	PlayCount int  `db:"play_count"`
	ChangeID  *int `db:"change_id"`
	Found     int  `db:"found"`
}

// difficultiesQuery returns what's shown of the sets that were found. Only
// changes to a status that a beatmap doesn't have on osu! are nominations.
const difficultiesQuery = `
	SELECT beatmaps.beatmap_id, beatmaps.beatmapset_id, beatmaps.song_name,
		beatmaps.file_name, COALESCE(beatmaps.bancho_creator_name, '') AS creator,
		beatmaps.ranked, beatmaps.bancho_ranked_status, beatmaps.star_rating,
		beatmaps.bpm, beatmaps.hit_length, beatmaps.playcount,
		last_change.id AS change_id, last_change.created_at AS changed_at,
		users.id AS nominator_id, users.username AS nominator_name
	FROM beatmaps
	LEFT JOIN beatmap_status_changes last_change
		ON last_change.id = (
			SELECT MAX(id) FROM beatmap_status_changes
			WHERE beatmap_id = beatmaps.beatmap_id
		)
		AND last_change.status = beatmaps.ranked
		AND NOT (
			IF(beatmaps.ranked = 3, 2, beatmaps.ranked)
			<=> IF(beatmaps.bancho_ranked_status = 3, 2, beatmaps.bancho_ranked_status)
		)
	LEFT JOIN users
		ON users.id = last_change.user_id AND users.privileges & 1 = 1
	WHERE beatmaps.beatmapset_id IN (?)
		AND beatmaps.mode = ?
		AND beatmaps.ranked IN (2, 3, 5)
		AND (
			NOT ?
			OR IF(beatmaps.ranked = 3, 2, beatmaps.ranked)
				<> IF(beatmaps.bancho_ranked_status = 3, 2, beatmaps.bancho_ranked_status)
			OR last_change.id IS NOT NULL
		)
	ORDER BY beatmaps.star_rating, beatmaps.beatmap_id`

type difficultyRow struct {
	BeatmapID    int      `db:"beatmap_id"`
	BeatmapsetID int      `db:"beatmapset_id"`
	SongName     string   `db:"song_name"`
	FileName     string   `db:"file_name"`
	Creator      string   `db:"creator"`
	Status       int      `db:"ranked"`
	OsuStatus    *int     `db:"bancho_ranked_status"`
	Stars        *float64 `db:"star_rating"`
	BPM          int      `db:"bpm"`
	HitLength    int      `db:"hit_length"`
	PlayCount    int      `db:"playcount"`
	nomination
}

// nomination has the columns of who last gave a beatmap a status that it
// doesn't have on osu!. All are null if nobody did.
type nomination struct {
	ChangeID      *int       `db:"change_id"`
	ChangedAt     *time.Time `db:"changed_at"`
	NominatorID   *int       `db:"nominator_id"`
	NominatorName *string    `db:"nominator_name"`
}

// by returns nil if nobody did, or if their profile is hidden.
func (n nomination) by() *nominator {
	if n.NominatorID == nil || n.NominatorName == nil {
		return nil
	}
	return &nominator{ID: *n.NominatorID, Username: *n.NominatorName}
}

// searchBeatmapsets returns a page of the sets that fit, and how many there are on all pages.
func searchBeatmapsets(db *sqlx.DB, search beatmapsetSearch) ([]foundBeatmapset, int, error) {
	query, args, err := sqlx.Named(searchQuery, search)
	if err != nil {
		return nil, 0, err
	}
	var found []foundSet
	if err := db.Select(&found, query, args...); err != nil {
		return nil, 0, err
	}
	if len(found) == 0 {
		return []foundBeatmapset{}, 0, nil
	}

	ids := make([]int, len(found))
	for i, set := range found {
		ids[i] = set.ID
	}
	query, args, err = sqlx.In(difficultiesQuery, ids, search.Mode, search.OnlyHere)
	if err != nil {
		return nil, 0, err
	}
	var rows []difficultyRow
	if err := db.Select(&rows, query, args...); err != nil {
		return nil, 0, err
	}
	difficulties := map[int][]difficultyRow{}
	for _, row := range rows {
		difficulties[row.BeatmapsetID] = append(difficulties[row.BeatmapsetID], row)
	}

	sets := make([]foundBeatmapset, 0, len(found))
	for _, set := range found {
		// One can lose its status between the two queries.
		if rows := difficulties[set.ID]; len(rows) > 0 {
			sets = append(sets, set.with(rows))
		}
	}
	return sets, found[0].Found, nil
}

func (set foundSet) with(rows []difficultyRow) foundBeatmapset {
	named, lastNomination := rows[0], nomination{}
	r := foundBeatmapset{ID: set.ID, PlayCount: set.PlayCount, Difficulties: make([]foundDifficulty, 0, len(rows))}
	for _, row := range rows {
		// Some sets have several songs. The first upload names it.
		if row.BeatmapID < named.BeatmapID {
			named = row
		}
		if row.ChangeID != nil {
			isLater := lastNomination.ChangeID == nil || *row.ChangeID > *lastNomination.ChangeID
			if set.ChangeID == nil && isLater || set.ChangeID != nil && *row.ChangeID == *set.ChangeID {
				lastNomination = row.nomination
			}
		}
		_, _, name := splitSongName(row.SongName, row.FileName)
		r.Difficulties = append(r.Difficulties, foundDifficulty{
			BeatmapID: row.BeatmapID, Name: name, Stars: row.Stars, Status: row.Status, OsuStatus: row.OsuStatus,
			BPM: row.BPM, HitLength: row.HitLength, PlayCount: row.PlayCount,
		})
	}
	r.Artist, r.Title, _ = splitSongName(named.SongName, named.FileName)
	r.Creator = named.Creator
	r.NominatedBy, r.NominatedAt = lastNomination.by(), lastNomination.ChangedAt
	return r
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

// likePattern returns the pattern for LIKE that finds a text anywhere. An empty
// text is everywhere.
func likePattern(text string) string {
	if text == "" {
		return "%"
	}
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text) + "%"
}

func beatmapsetSearchFromQuery(query func(string) string) (beatmapsetSearch, common.CodeMessager) {
	s := beatmapsetSearch{
		OnlyHere: query("only_akatsuki") == "1",
		AnyStars: query("min_stars") == "" && query("max_stars") == "",
		MaxStars: math.MaxFloat32,
		Sort:     "newest",
	}
	if len(query("q")) > longestSearch {
		return s, common.Refuse(400, "search_too_long", "The search is too long.")
	}
	words := strings.Fields(query("q"))
	if len(words) > 6 {
		words = append(words[:5], strings.Join(words[5:], " "))
	}
	words = append(words, make([]string, 6-len(words))...)
	s.Word1, s.Word2, s.Word3 = likePattern(words[0]), likePattern(words[1]), likePattern(words[2])
	s.Word4, s.Word5, s.Word6 = likePattern(words[3]), likePattern(words[4]), likePattern(words[5])

	if mode := query("mode"); mode != "" {
		var err error
		if s.Mode, err = strconv.Atoi(mode); err != nil || s.Mode < 0 || s.Mode > 3 {
			return s, common.Refuse(400, "wrong_mode", "The mode has to be from 0 to 3.")
		}
	}
	switch query("status") {
	case "":
	case "ranked":
		s.Status = 2
	case "loved":
		s.Status = 5
	default:
		return s, common.Refuse(400, "wrong_status", "The status has to be ranked or loved.")
	}
	for name, stars := range map[string]*float64{"min_stars": &s.MinStars, "max_stars": &s.MaxStars} {
		if query(name) == "" {
			continue
		}
		var err error
		if *stars, err = strconv.ParseFloat(query(name), 32); err != nil || math.IsNaN(*stars) || math.IsInf(*stars, 0) {
			return s, common.Refuse(400, "wrong_stars", "The stars have to be numbers.")
		}
	}
	switch sort := query("sort"); sort {
	case "":
	case "newest", "plays", "stars":
		s.Sort = sort
	default:
		return s, common.Refuse(400, "wrong_sort", "They can be sorted by newest, plays or stars.")
	}

	s.Length = common.Int(query("l"))
	if s.Length < 1 || s.Length > mostSetsPerPage {
		s.Length = mostSetsPerPage
	}
	s.Offset = (min(max(common.Int(query("p")), 1), lastPage) - 1) * s.Length
	return s, nil
}

// BeatmapsetSearchGET returns the beatmapsets with ranked or loved
// difficulties that fit what somebody is looking for.
func BeatmapsetSearchGET(md common.MethodData) common.CodeMessager {
	search, refusal := beatmapsetSearchFromQuery(md.Query)
	if refusal != nil {
		return refusal
	}
	resp := beatmapsetSearchResponse{ResponseBase: common.ResponseBase{Code: 200}}

	// Those without a text are what most visitors see, and take the longest.
	cacheKey := ""
	if md.Query("q") == "" {
		cacheKey = fmt.Sprintf("api:beatmapset_search:%+v", search)
		if cached, err := md.R.Get(cacheKey).Bytes(); err == nil && json.Unmarshal(cached, &resp) == nil {
			return resp
		}
	}

	var err error
	resp.Beatmapsets, resp.Found, err = searchBeatmapsets(md.DB, search)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if cacheKey != "" {
		if answer, err := json.Marshal(resp); err == nil {
			md.R.Set(cacheKey, answer, time.Minute)
		}
	}
	return resp
}
