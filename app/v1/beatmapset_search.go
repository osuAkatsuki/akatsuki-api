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
	Pick         pick              `json:"pick"`
}

// pick is the difficulty of a set, with mods, that fits best what somebody
// searches for.
type pick struct {
	BeatmapID int `json:"beatmap_id" db:"beatmap_id"`
	Mods      int `json:"mods" db:"mods"`
	// PP is for a play with 98% accuracy and without misses. It's null for
	// loved beatmaps, and for those that it isn't known of.
	PP *float64 `json:"pp" db:"pp"`
	// Stars are those with the mods. They're null if they aren't known.
	Stars *float64 `json:"stars" db:"stars"`
	// Popularity is the share of active players who have it among their 50 best
	// plays with these mods.
	Popularity float64 `json:"popularity" db:"popularity"`
	// Tags are those that players on osu! gave the difficulty, the most votes first.
	Tags []tagOfBeatmap `json:"tags" db:"-"`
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
	// Loved finds loved beatmaps instead of ranked ones.
	Loved bool `db:"loved"`
	// Playstyle is 0 for vanilla, 1 for relax and 2 for autopilot.
	Playstyle int `db:"playstyle"`
	// UsualMods takes each beatmap with the mods that most players farm it
	// with, or without mods if nobody does.
	UsualMods bool    `db:"usual_mods"`
	Mods      int     `db:"mods"`
	AnyPP     bool    `db:"any_pp"`
	MinPP     float64 `db:"min_pp"`
	MaxPP     float64 `db:"max_pp"`
	// The length in seconds and the BPM are those with the mods.
	MinLength float64 `db:"min_length"`
	MaxLength float64 `db:"max_length"`
	MinBPM    float64 `db:"min_bpm"`
	MaxBPM    float64 `db:"max_bpm"`
	// Each tag has to be on the difficulty. 0 is for none. The first ones are set first.
	Tag1 int `db:"tag_1"`
	Tag2 int `db:"tag_2"`
	Tag3 int `db:"tag_3"`
	// NotPlayedBy leaves out what this player has a score on. 0 is for nobody.
	NotPlayedBy int `db:"not_played_by"`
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
	// Sort is popular, pp, newest, plays, or match for how well the tags fit.
	Sort   string `db:"sort"`
	Offset int    `db:"offset"`
	Length int    `db:"length"`
}

// searchQuery finds the sets with a difficulty that fits everything. The time
// limit, in milliseconds, keeps a search from slowing down the game. Approved is
// the same as ranked, except for its name.
//
// Sorted by how many farm them or by pp, and without a text, it only looks at
// what somebody has among their best plays: that's a small part, and without the
// beatmaps that give thousands of pp because nobody can play them.
//
// Newer sets have higher ids. That's also the only thing that says how new
// those are that osu! ranked or loved.
//
// All it needs of a beatmap is in beatmaps_idx_search, which is why it looks up
// the md5 separately. MySQL would prefer the ignored indexes, which are slower.
//
// What a player has played is joined as a list, or MySQL may look through all
// their scores for each beatmap. Their index keeps it from reading failed ones.
const searchQuery = `
	SELECT /*+ MAX_EXECUTION_TIME(3000) */
		fitting.beatmapset_id,
		SUM(fitting.play_count) AS play_count,
		MAX(fitting.change_id) AS change_id,
		MAX(IF(fitting.place = 1, fitting.beatmap_id, NULL)) AS beatmap_id,
		MAX(IF(fitting.place = 1, fitting.mods, NULL)) AS mods,
		MAX(IF(fitting.place = 1, fitting.pp, NULL)) AS pp,
		MAX(IF(fitting.place = 1, fitting.stars, NULL)) AS stars,
		MAX(IF(fitting.place = 1, fitting.popularity, NULL)) AS popularity,
		COUNT(*) OVER () AS found
	FROM (
		SELECT beatmaps.beatmapset_id, beatmaps.beatmap_id, beatmaps.playcount AS play_count,
			last_change.id AS change_id,
			beatmap_pp.mods, beatmap_pp.pp, beatmap_pp.stars, beatmap_pp.popularity,
			COALESCE(tag_1.strength, 0) + COALESCE(tag_2.strength, 0) + COALESCE(tag_3.strength, 0) AS tag_match,
			ROW_NUMBER() OVER (
				PARTITION BY beatmaps.beatmapset_id
				ORDER BY
					IF(:sort = 'match', COALESCE(tag_1.strength, 0) + COALESCE(tag_2.strength, 0) + COALESCE(tag_3.strength, 0), 0) DESC,
					IF(:sort = 'pp', beatmap_pp.pp, beatmap_pp.popularity) DESC,
					beatmap_pp.pp DESC, beatmap_pp.stars DESC, beatmap_pp.beatmap_id
			) AS place
		FROM beatmap_pp
		JOIN beatmaps IGNORE INDEX (mode, ranked) ON beatmaps.beatmap_id = beatmap_pp.beatmap_id
		LEFT JOIN beatmap_tags tag_1
			ON :tag_1 <> 0 AND tag_1.tag_id = :tag_1
			AND tag_1.beatmap_id = beatmap_pp.beatmap_id AND tag_1.votes >= 2
		LEFT JOIN beatmap_tags tag_2
			ON :tag_2 <> 0 AND tag_2.tag_id = :tag_2
			AND tag_2.beatmap_id = beatmap_pp.beatmap_id AND tag_2.votes >= 2
		LEFT JOIN beatmap_tags tag_3
			ON :tag_3 <> 0 AND tag_3.tag_id = :tag_3
			AND tag_3.beatmap_id = beatmap_pp.beatmap_id AND tag_3.votes >= 2
		LEFT JOIN beatmap_status_changes last_change
			ON :only_here
			AND last_change.id = (
				SELECT MAX(id) FROM beatmap_status_changes
				WHERE beatmap_id = beatmaps.beatmap_id
			)
			AND last_change.status = beatmaps.ranked
		LEFT JOIN (
			SELECT beatmaps.beatmap_id
			FROM scores FORCE INDEX (scores_idx_userid_play_mode_completed_pp)
			JOIN beatmaps ON beatmaps.beatmap_md5 = scores.beatmap_md5
			WHERE :not_played_by <> 0 AND :playstyle = 0
				AND scores.userid = :not_played_by
				AND scores.play_mode = :mode AND scores.completed = 3
			UNION
			SELECT beatmaps.beatmap_id
			FROM scores_relax FORCE INDEX (scores_relax_idx_userid_play_mode_completed_pp)
			JOIN beatmaps ON beatmaps.beatmap_md5 = scores_relax.beatmap_md5
			WHERE :not_played_by <> 0 AND :playstyle = 1
				AND scores_relax.userid = :not_played_by
				AND scores_relax.play_mode = :mode AND scores_relax.completed = 3
			UNION
			SELECT beatmaps.beatmap_id
			FROM scores_ap FORCE INDEX (scores_ap_idx_userid_play_mode_completed_pp)
			JOIN beatmaps ON beatmaps.beatmap_md5 = scores_ap.beatmap_md5
			WHERE :not_played_by <> 0 AND :playstyle = 2
				AND scores_ap.userid = :not_played_by
				AND scores_ap.play_mode = :mode AND scores_ap.completed = 3
		) played ON played.beatmap_id = beatmap_pp.beatmap_id
		WHERE beatmap_pp.mode = :mode AND beatmaps.mode = :mode
			AND beatmap_pp.playstyle = :playstyle
			AND ((:usual_mods AND beatmap_pp.is_usual = 1) OR (NOT :usual_mods AND beatmap_pp.mods = :mods))
			AND (:any_pp OR beatmap_pp.pp BETWEEN :min_pp AND :max_pp)
			AND (:any_stars OR beatmap_pp.stars BETWEEN :min_stars AND :max_stars)
			AND (:tag_1 = 0 OR tag_1.beatmap_id IS NOT NULL)
			AND (:tag_2 = 0 OR tag_2.beatmap_id IS NOT NULL)
			AND (:tag_3 = 0 OR tag_3.beatmap_id IS NOT NULL)
			AND beatmap_pp.best_plays >= IF(:word_1 = '%' AND (:sort = 'pp' OR (:sort = 'popular' AND :tag_1 = 0)), 1, 0)
			AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
			AND beatmaps.hit_length / IF(beatmap_pp.mods & 64, 1.5, 1) BETWEEN :min_length AND :max_length
			AND beatmaps.bpm * IF(beatmap_pp.mods & 64, 1.5, 1) BETWEEN :min_bpm AND :max_bpm
			AND played.beatmap_id IS NULL
			AND (:word_1 = '%' OR beatmaps.search_text LIKE :word_1)
			AND (:word_2 = '%' OR beatmaps.search_text LIKE :word_2)
			AND (:word_3 = '%' OR beatmaps.search_text LIKE :word_3)
			AND (:word_4 = '%' OR beatmaps.search_text LIKE :word_4)
			AND (:word_5 = '%' OR beatmaps.search_text LIKE :word_5)
			AND (:word_6 = '%' OR beatmaps.search_text LIKE :word_6)
			AND (
				NOT :only_here
				OR IF(beatmaps.ranked = 3, 2, beatmaps.ranked)
					<> IF(beatmaps.bancho_ranked_status = 3, 2, beatmaps.bancho_ranked_status)
				-- Nobody knows what it is on osu!, but one of our nominators gave it this one.
				OR (beatmaps.bancho_ranked_status IS NULL AND last_change.id IS NOT NULL)
			)
	) fitting
	GROUP BY fitting.beatmapset_id
	ORDER BY
		CASE :sort
			WHEN 'popular' THEN MAX(fitting.popularity)
			WHEN 'pp' THEN MAX(fitting.pp)
			WHEN 'match' THEN MAX(fitting.tag_match)
			WHEN 'plays' THEN SUM(fitting.play_count)
			ELSE MAX(fitting.change_id)
		END DESC,
		fitting.beatmapset_id DESC
	LIMIT :offset, :length`

// everySetQuery finds the same as searchQuery when nothing limits which
// difficulties fit. Most visitors who sort by newest or plays want that. It's
// all in one index, and so many times faster than looking at every difficulty.
const everySetQuery = `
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
		AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
		AND (
			NOT :only_here
			OR IF(beatmaps.ranked = 3, 2, beatmaps.ranked)
				<> IF(beatmaps.bancho_ranked_status = 3, 2, beatmaps.bancho_ranked_status)
			-- Nobody knows what it is on osu!, but one of our nominators gave it this one.
			OR (beatmaps.bancho_ranked_status IS NULL AND last_change.id IS NOT NULL)
		)
	GROUP BY beatmaps.beatmapset_id
	ORDER BY
		IF(:sort = 'plays', SUM(beatmaps.playcount), MAX(last_change.id)) DESC,
		beatmaps.beatmapset_id DESC
	LIMIT :offset, :length`

// usualPicksQuery returns the difficulties that everySetQuery found in these
// sets, with their usual mods. Those that most players farm come first. What got
// its status since performance-service last looked has no pp yet.
const usualPicksQuery = `
	SELECT beatmaps.beatmapset_id, beatmaps.beatmap_id, COALESCE(beatmap_pp.mods, 0) AS mods,
		beatmap_pp.pp, beatmap_pp.stars,
		COALESCE(beatmap_pp.popularity, 0) AS popularity
	FROM beatmaps
	LEFT JOIN beatmap_pp
		ON beatmap_pp.beatmap_id = beatmaps.beatmap_id
		AND beatmap_pp.playstyle = :playstyle AND beatmap_pp.is_usual = 1
	LEFT JOIN beatmap_status_changes last_change
		ON last_change.id = (
			SELECT MAX(id) FROM beatmap_status_changes
			WHERE beatmap_id = beatmaps.beatmap_id
		)
		AND last_change.status = beatmaps.ranked
	WHERE beatmaps.beatmapset_id IN (:sets)
		AND beatmaps.mode = :mode
		AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
		AND (
			NOT :only_here
			OR IF(beatmaps.ranked = 3, 2, beatmaps.ranked)
				<> IF(beatmaps.bancho_ranked_status = 3, 2, beatmaps.bancho_ranked_status)
			OR (beatmaps.bancho_ranked_status IS NULL AND last_change.id IS NOT NULL)
		)
	ORDER BY popularity DESC, pp DESC, stars DESC, beatmaps.beatmap_id`

type foundSet struct {
	ID        int  `db:"beatmapset_id"`
	PlayCount int  `db:"play_count"`
	ChangeID  *int `db:"change_id"`
	Found     int  `db:"found"`
	pick
}

// difficultiesQuery returns what's shown of the sets that were found. Only
// changes to a status that a beatmap doesn't have on osu! are nominations.
const difficultiesQuery = `
	SELECT beatmaps.beatmap_id, beatmaps.beatmapset_id, beatmaps.song_name,
		beatmaps.file_name, COALESCE(beatmaps.bancho_creator_name, '') AS creator,
		beatmaps.ranked, beatmaps.bancho_ranked_status, without_mods.stars,
		beatmaps.bpm, beatmaps.hit_length, beatmaps.playcount,
		last_change.id AS change_id, last_change.created_at AS changed_at,
		users.id AS nominator_id, users.username AS nominator_name
	FROM beatmaps
	LEFT JOIN beatmap_pp without_mods
		ON without_mods.beatmap_id = beatmaps.beatmap_id
		AND without_mods.playstyle = 0 AND without_mods.mods = 0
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
	ORDER BY without_mods.stars, beatmaps.beatmap_id`

type difficultyRow struct {
	BeatmapID    int      `db:"beatmap_id"`
	BeatmapsetID int      `db:"beatmapset_id"`
	SongName     string   `db:"song_name"`
	FileName     string   `db:"file_name"`
	Creator      string   `db:"creator"`
	Status       int      `db:"ranked"`
	OsuStatus    *int     `db:"bancho_ranked_status"`
	Stars        *float64 `db:"stars"`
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

// findsEverySet tells whether every difficulty with the status fits. Those that
// are sorted by popular or pp have to be among somebody's best plays.
func (s beatmapsetSearch) findsEverySet() bool {
	return (s.Sort == "newest" || s.Sort == "plays") &&
		s.UsualMods && s.AnyPP && s.AnyStars &&
		s.MinLength <= 0 && s.MaxLength == math.MaxFloat32 &&
		s.MinBPM <= 0 && s.MaxBPM == math.MaxFloat32 &&
		s.Tag1 == 0 && s.NotPlayedBy == 0 && s.Word1 == "%"
}

func findSets(db *sqlx.DB, search beatmapsetSearch) ([]foundSet, error) {
	query, args, err := sqlx.Named(searchQuery, search)
	if err != nil {
		return nil, err
	}
	var found []foundSet
	return found, db.Select(&found, query, args...)
}

func findEverySet(db *sqlx.DB, search beatmapsetSearch) ([]foundSet, error) {
	query, args, err := sqlx.Named(everySetQuery, search)
	if err != nil {
		return nil, err
	}
	var found []foundSet
	if err := db.Select(&found, query, args...); err != nil || len(found) == 0 {
		return nil, err
	}

	ids := make([]int, len(found))
	for i, set := range found {
		ids[i] = set.ID
	}
	query, args, err = sqlx.Named(usualPicksQuery, struct {
		beatmapsetSearch
		Sets []int `db:"sets"`
	}{search, ids})
	if err != nil {
		return nil, err
	}
	query, args, err = sqlx.In(query, args...)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		SetID int `db:"beatmapset_id"`
		pick
	}
	if err := db.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	picks := map[int]pick{}
	for _, row := range rows {
		if _, isWorse := picks[row.SetID]; !isWorse {
			picks[row.SetID] = row.pick
		}
	}
	for i, set := range found {
		found[i].pick = picks[set.ID]
	}
	return found, nil
}

// searchBeatmapsets returns a page of the sets that fit, and how many there are on all pages.
func searchBeatmapsets(db *sqlx.DB, search beatmapsetSearch) ([]foundBeatmapset, int, error) {
	find := findSets
	if search.findsEverySet() {
		find = findEverySet
	}
	found, err := find(db, search)
	if err != nil {
		return nil, 0, err
	}
	if len(found) == 0 {
		return []foundBeatmapset{}, 0, nil
	}

	ids := make([]int, len(found))
	for i, set := range found {
		ids[i] = set.ID
	}
	query, args, err := sqlx.In(difficultiesQuery, ids, search.Mode, search.OnlyHere)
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

	picked := make([]int, len(found))
	for i, set := range found {
		picked[i] = set.BeatmapID
	}
	tags, err := tagsOfBeatmaps(db, picked)
	if err != nil {
		return nil, 0, err
	}

	sets := make([]foundBeatmapset, 0, len(found))
	for _, set := range found {
		// One can lose its status between the two queries.
		if rows := difficulties[set.ID]; len(rows) > 0 {
			found := set.with(rows)
			if found.Pick.Tags = tags[set.BeatmapID]; found.Pick.Tags == nil {
				found.Pick.Tags = []tagOfBeatmap{}
			}
			sets = append(sets, found)
		}
	}
	return sets, found[0].Found, nil
}

func (set foundSet) with(rows []difficultyRow) foundBeatmapset {
	named, lastNomination := rows[0], nomination{}
	r := foundBeatmapset{ID: set.ID, PlayCount: set.PlayCount, Pick: set.pick, Difficulties: make([]foundDifficulty, 0, len(rows))}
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

// beatmapsetSearchFromQuery also takes who searches, or 0.
func beatmapsetSearchFromQuery(player int, query func(string) string) (beatmapsetSearch, common.CodeMessager) {
	s := beatmapsetSearch{
		OnlyHere:  query("only_akatsuki") == "1",
		AnyStars:  query("min_stars") == "" && query("max_stars") == "",
		MaxStars:  math.MaxFloat32,
		UsualMods: query("mods") == "",
		AnyPP:     query("min_pp") == "" && query("max_pp") == "",
		MaxPP:     math.MaxFloat32, MaxLength: math.MaxFloat32, MaxBPM: math.MaxFloat32,
		Sort: "popular",
	}
	if query("not_played") == "1" {
		s.NotPlayedBy = player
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
	if playstyle := query("playstyle"); playstyle != "" {
		var err error
		if s.Playstyle, err = strconv.Atoi(playstyle); err != nil || s.Playstyle < 0 || s.Playstyle > 2 {
			return s, common.Refuse(400, "wrong_playstyle", "The playstyle has to be from 0 to 2.")
		}
	}
	if !s.UsualMods {
		var err error
		if s.Mods, err = strconv.Atoi(query("mods")); err != nil {
			return s, common.Refuse(400, "wrong_mods", "The mods have to be a number.")
		}
	}
	for name, limit := range map[string]*float64{
		"min_stars": &s.MinStars, "max_stars": &s.MaxStars,
		"min_pp": &s.MinPP, "max_pp": &s.MaxPP,
		"min_length": &s.MinLength, "max_length": &s.MaxLength,
		"min_bpm": &s.MinBPM, "max_bpm": &s.MaxBPM,
	} {
		if query(name) == "" {
			continue
		}
		var err error
		if *limit, err = strconv.ParseFloat(query(name), 32); err != nil || math.IsNaN(*limit) || math.IsInf(*limit, 0) {
			return s, common.Refuse(400, "wrong_range", "The stars, pp, length and BPM have to be numbers.")
		}
	}
	for i, tag := range strings.FieldsFunc(query("tags"), func(c rune) bool { return c == ',' }) {
		id, err := strconv.Atoi(tag)
		if err != nil || id < 1 || i >= 3 {
			return s, common.Refuse(400, "wrong_tags", "The tags have to be the ids of at most three.")
		}
		*[]*int{&s.Tag1, &s.Tag2, &s.Tag3}[i] = id
	}
	switch query("status") {
	case "", "ranked":
	case "loved":
		s.Loved, s.Sort = true, "newest"
	default:
		return s, common.Refuse(400, "wrong_status", "The status has to be ranked or loved.")
	}
	switch sort := query("sort"); sort {
	case "":
	case "newest", "plays":
		s.Sort = sort
	case "match":
		if s.Tag1 == 0 {
			return s, common.Refuse(400, "wrong_sort", "Only a search for tags can be sorted by how well they fit.")
		}
		s.Sort = sort
	case "popular", "pp":
		if s.Loved {
			return s, common.Refuse(400, "wrong_sort", "Loved beatmaps give no pp, so they can only be sorted by newest or plays.")
		}
		s.Sort = sort
	default:
		return s, common.Refuse(400, "wrong_sort", "They can be sorted by popular, pp, newest, plays or match.")
	}

	s.Length = common.Int(query("l"))
	if s.Length < 1 || s.Length > mostSetsPerPage {
		s.Length = mostSetsPerPage
	}
	s.Offset = (min(max(common.Int(query("p")), 1), lastPage) - 1) * s.Length
	return s, nil
}

// cacheKey returns where the answer is remembered for a moment, or nothing if it
// isn't. Those without a text are what most visitors see, and take the longest.
// It only has what was understood of the request, which may also have a token.
func (s beatmapsetSearch) cacheKey() string {
	if s.Word1 != "%" || s.NotPlayedBy != 0 {
		return ""
	}
	return fmt.Sprintf("api:beatmapset_search:%+v", s)
}

// BeatmapsetSearchGET returns the beatmapsets with ranked or loved
// difficulties that fit what somebody is looking for.
func BeatmapsetSearchGET(md common.MethodData) common.CodeMessager {
	search, refusal := beatmapsetSearchFromQuery(md.ID(), md.Query)
	if refusal != nil {
		return refusal
	}
	resp := beatmapsetSearchResponse{ResponseBase: common.ResponseBase{Code: 200}}

	cacheKey := search.cacheKey()
	if cacheKey != "" {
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
