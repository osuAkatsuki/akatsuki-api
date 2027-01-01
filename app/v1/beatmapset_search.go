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
	// OsuStatus is -1 if osu! no longer has it.
	OsuStatus int `json:"osu_status"`
	BPM       int `json:"bpm"`
	HitLength int `json:"hit_length"`
	PlayCount int `json:"play_count"`
}

type foundBeatmapset struct {
	ID     int    `json:"id"`
	Artist string `json:"artist"`
	Title  string `json:"title"`
	// Creator is empty if it isn't known.
	Creator string `json:"creator"`
	// PlayCount is of all ranked difficulties of the mode, or of all loved ones, also
	// those that don't fit.
	PlayCount int `json:"play_count"`
	// NominatedBy is who last gave the picked difficulty a status that it
	// doesn't have on osu!. It's null if nobody did, or if their profile is
	// hidden.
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
	// HasMore tells whether there's another page after this one.
	HasMore     bool              `json:"has_more"`
	Beatmapsets []foundBeatmapset `json:"beatmapsets"`
}

const (
	mostSetsPerPage = 50
	// lastPage keeps the numbers small enough to calculate with.
	lastPage = 1_000_000
	// longestSearch is more than what the longest names need.
	longestSearch = 300
)

// beatmapsetSearch has the values of the queries below.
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
	// TagCount is how many of them are set. No two are the same.
	TagCount int `db:"tag_count"`
	// KeyCount is of mania beatmaps. 0 is for any.
	KeyCount int `db:"key_count"`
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

// The queries below find a page of sets with a difficulty that fits everything.
// Which ones are used depends on what finds them fastest (see setsQueries). The time
// limit, in milliseconds, keeps a search from slowing down the game. Approved is
// the same as ranked, except for its name.
//
// beatmap_pp has a row for each of 18 combinations of mods and each playstyle, and
// most of it isn't in memory. So it's only read from indexes that have those of one
// combination, or those with the usual mods, next to each other. Looking up tens of
// thousands of beatmaps anywhere else takes seconds.
//
// What got its status since performance-service last looked has no row there yet.
// It's found without mods, unless the pp or the stars matter.
//
// The scores of a player are read as a list if many beatmaps may have to be
// compared with them, and looked up for each beatmap if it's only a few.

// newestSetsQuery looks at one set after the other, and stops when it has enough.
// It only looks at the newest 2,000: if a page of them doesn't fit, hardly any do,
// and matchingSetsQuery finds those faster.
//
// Newer sets have higher ids. That's also the only thing that says how new those
// are that osu! ranked or loved.
//
// The hint keeps MySQL from looking for the difficulties of all sets first.
//
// A player's scores are looked up last. That's why it names beatmap_pp.mode instead
// of :mode.
const newestSetsQuery = `
	SELECT /*+ MAX_EXECUTION_TIME(3000) NO_SEMIJOIN(@fitting) */ sets.beatmapset_id
	FROM beatmapset_play_counts sets
	WHERE sets.mode = :mode AND sets.is_loved = :loved
		AND sets.beatmapset_id >= COALESCE((
			SELECT beatmapset_id FROM beatmapset_play_counts
			WHERE mode = :mode AND is_loved = :loved
			ORDER BY beatmapset_id DESC
			LIMIT 2000, 1
		), 0)
		AND EXISTS (
			SELECT /*+ QB_NAME(fitting) */ 1
			FROM beatmaps FORCE INDEX (beatmapset_id)
			LEFT JOIN beatmap_pp FORCE INDEX (beatmap_pp_idx_with_mods, beatmap_pp_idx_with_usual_mods)
				ON beatmap_pp.beatmap_id = beatmaps.beatmap_id AND beatmap_pp.playstyle = :playstyle
				AND ((:usual_mods AND beatmap_pp.is_usual = 1) OR (NOT :usual_mods AND beatmap_pp.mods = :mods))
			WHERE beatmaps.beatmapset_id = sets.beatmapset_id
				AND beatmaps.mode = :mode
				AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
				AND (beatmap_pp.beatmap_id IS NOT NULL OR :usual_mods)
				AND (:any_pp OR beatmap_pp.pp BETWEEN :min_pp AND :max_pp)
				AND (:any_stars OR beatmap_pp.stars BETWEEN :min_stars AND :max_stars)
				AND beatmaps.hit_length / CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_length AND :max_length
				AND beatmaps.bpm * CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_bpm AND :max_bpm
				AND (:key_count = 0 OR beatmaps.key_count = :key_count)
				AND (:word_1 = '%' OR beatmaps.search_text LIKE :word_1)
				AND (:word_2 = '%' OR beatmaps.search_text LIKE :word_2)
				AND (:word_3 = '%' OR beatmaps.search_text LIKE :word_3)
				AND (:word_4 = '%' OR beatmaps.search_text LIKE :word_4)
				AND (:word_5 = '%' OR beatmaps.search_text LIKE :word_5)
				AND (:word_6 = '%' OR beatmaps.search_text LIKE :word_6)
				AND (NOT :only_here OR beatmaps.ranked <> beatmaps.bancho_ranked_status)
				AND NOT (:not_played_by <> 0 AND :playstyle = 0 AND EXISTS (
					SELECT 1 FROM scores
					WHERE scores.beatmap_md5 = beatmaps.beatmap_md5 AND scores.play_mode = COALESCE(beatmap_pp.mode, :mode)
						AND scores.completed = 3 AND scores.userid = :not_played_by
				))
				AND NOT (:not_played_by <> 0 AND :playstyle = 1 AND EXISTS (
					SELECT 1 FROM scores_relax
					WHERE scores_relax.beatmap_md5 = beatmaps.beatmap_md5 AND scores_relax.play_mode = COALESCE(beatmap_pp.mode, :mode)
						AND scores_relax.completed = 3 AND scores_relax.userid = :not_played_by
				))
				AND NOT (:not_played_by <> 0 AND :playstyle = 2 AND EXISTS (
					SELECT 1 FROM scores_ap
					WHERE scores_ap.beatmap_md5 = beatmaps.beatmap_md5 AND scores_ap.play_mode = COALESCE(beatmap_pp.mode, :mode)
						AND scores_ap.completed = 3 AND scores_ap.userid = :not_played_by
				))
		)
	ORDER BY sets.beatmapset_id DESC
	LIMIT :offset, :length`

// mostPlayedSetsQuery is the same as newestSetsQuery in another order. MySQL only
// reads the sets in the order of an index if the query names exactly that one.
const mostPlayedSetsQuery = `
	SELECT /*+ MAX_EXECUTION_TIME(3000) NO_SEMIJOIN(@fitting) */ sets.beatmapset_id
	FROM beatmapset_play_counts sets
	WHERE sets.mode = :mode AND sets.is_loved = :loved
		AND sets.play_count >= COALESCE((
			SELECT play_count FROM beatmapset_play_counts
			WHERE mode = :mode AND is_loved = :loved
			ORDER BY play_count DESC
			LIMIT 2000, 1
		), 0)
		AND EXISTS (
			SELECT /*+ QB_NAME(fitting) */ 1
			FROM beatmaps FORCE INDEX (beatmapset_id)
			LEFT JOIN beatmap_pp FORCE INDEX (beatmap_pp_idx_with_mods, beatmap_pp_idx_with_usual_mods)
				ON beatmap_pp.beatmap_id = beatmaps.beatmap_id AND beatmap_pp.playstyle = :playstyle
				AND ((:usual_mods AND beatmap_pp.is_usual = 1) OR (NOT :usual_mods AND beatmap_pp.mods = :mods))
			WHERE beatmaps.beatmapset_id = sets.beatmapset_id
				AND beatmaps.mode = :mode
				AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
				AND (beatmap_pp.beatmap_id IS NOT NULL OR :usual_mods)
				AND (:any_pp OR beatmap_pp.pp BETWEEN :min_pp AND :max_pp)
				AND (:any_stars OR beatmap_pp.stars BETWEEN :min_stars AND :max_stars)
				AND beatmaps.hit_length / CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_length AND :max_length
				AND beatmaps.bpm * CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_bpm AND :max_bpm
				AND (:key_count = 0 OR beatmaps.key_count = :key_count)
				AND (:word_1 = '%' OR beatmaps.search_text LIKE :word_1)
				AND (:word_2 = '%' OR beatmaps.search_text LIKE :word_2)
				AND (:word_3 = '%' OR beatmaps.search_text LIKE :word_3)
				AND (:word_4 = '%' OR beatmaps.search_text LIKE :word_4)
				AND (:word_5 = '%' OR beatmaps.search_text LIKE :word_5)
				AND (:word_6 = '%' OR beatmaps.search_text LIKE :word_6)
				AND (NOT :only_here OR beatmaps.ranked <> beatmaps.bancho_ranked_status)
				AND NOT (:not_played_by <> 0 AND :playstyle = 0 AND EXISTS (
					SELECT 1 FROM scores
					WHERE scores.beatmap_md5 = beatmaps.beatmap_md5 AND scores.play_mode = COALESCE(beatmap_pp.mode, :mode)
						AND scores.completed = 3 AND scores.userid = :not_played_by
				))
				AND NOT (:not_played_by <> 0 AND :playstyle = 1 AND EXISTS (
					SELECT 1 FROM scores_relax
					WHERE scores_relax.beatmap_md5 = beatmaps.beatmap_md5 AND scores_relax.play_mode = COALESCE(beatmap_pp.mode, :mode)
						AND scores_relax.completed = 3 AND scores_relax.userid = :not_played_by
				))
				AND NOT (:not_played_by <> 0 AND :playstyle = 2 AND EXISTS (
					SELECT 1 FROM scores_ap
					WHERE scores_ap.beatmap_md5 = beatmaps.beatmap_md5 AND scores_ap.play_mode = COALESCE(beatmap_pp.mode, :mode)
						AND scores_ap.completed = 3 AND scores_ap.userid = :not_played_by
				))
		)
	ORDER BY sets.play_count DESC, sets.beatmapset_id DESC
	LIMIT :offset, :length`

// taggedSetsQuery starts with the beatmaps that have all of the tags, which are a
// few thousand at most.
//
// Sorted by pp, without a text, it leaves out what nobody farms, as
// farmedSetsQuery does.
const taggedSetsQuery = `
	WITH tagged AS (
		SELECT beatmap_id, SUM(strength) AS strength
		FROM beatmap_tags
		WHERE tag_id IN (:tag_1, :tag_2, :tag_3) AND votes >= 2
		GROUP BY beatmap_id
		HAVING COUNT(*) = :tag_count
	),
	played AS (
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
	)
	SELECT /*+ MAX_EXECUTION_TIME(3000) JOIN_ORDER(tagged, beatmaps, beatmap_pp, sets) */
		beatmaps.beatmapset_id
	FROM tagged
	JOIN beatmaps FORCE INDEX (PRIMARY) ON beatmaps.beatmap_id = tagged.beatmap_id
	LEFT JOIN beatmap_pp FORCE INDEX (beatmap_pp_idx_with_mods, beatmap_pp_idx_with_usual_mods)
		ON beatmap_pp.beatmap_id = beatmaps.beatmap_id AND beatmap_pp.playstyle = :playstyle
		AND ((:usual_mods AND beatmap_pp.is_usual = 1) OR (NOT :usual_mods AND beatmap_pp.mods = :mods))
	JOIN beatmapset_play_counts sets
		ON sets.mode = :mode AND sets.is_loved = :loved AND sets.beatmapset_id = beatmaps.beatmapset_id
	LEFT JOIN played ON played.beatmap_id = beatmaps.beatmap_id
	LEFT JOIN beatmap_status_changes last_change
		ON :only_here AND :sort = 'newest'
		AND last_change.id = (
			SELECT MAX(id) FROM beatmap_status_changes
			WHERE beatmap_id = beatmaps.beatmap_id
		)
		AND last_change.status = beatmaps.ranked
	WHERE beatmaps.mode = :mode
		AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
		AND (:sort <> 'pp' OR :word_1 <> '%' OR beatmap_pp.best_plays >= 1)
		AND (beatmap_pp.beatmap_id IS NOT NULL OR :usual_mods)
		AND (:any_pp OR beatmap_pp.pp BETWEEN :min_pp AND :max_pp)
		AND (:any_stars OR beatmap_pp.stars BETWEEN :min_stars AND :max_stars)
		AND beatmaps.hit_length / CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_length AND :max_length
		AND beatmaps.bpm * CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_bpm AND :max_bpm
		AND (:key_count = 0 OR beatmaps.key_count = :key_count)
		AND (:word_1 = '%' OR beatmaps.search_text LIKE :word_1)
		AND (:word_2 = '%' OR beatmaps.search_text LIKE :word_2)
		AND (:word_3 = '%' OR beatmaps.search_text LIKE :word_3)
		AND (:word_4 = '%' OR beatmaps.search_text LIKE :word_4)
		AND (:word_5 = '%' OR beatmaps.search_text LIKE :word_5)
		AND (:word_6 = '%' OR beatmaps.search_text LIKE :word_6)
		AND (NOT :only_here OR beatmaps.ranked <> beatmaps.bancho_ranked_status)
		AND played.beatmap_id IS NULL
	GROUP BY beatmaps.beatmapset_id
	ORDER BY
		CASE :sort
			WHEN 'match' THEN MAX(tagged.strength)
			WHEN 'popular' THEN MAX(beatmap_pp.popularity)
			WHEN 'pp' THEN MAX(beatmap_pp.pp)
			WHEN 'plays' THEN MAX(sets.play_count)
			ELSE MAX(last_change.id)
		END DESC,
		beatmaps.beatmapset_id DESC
	LIMIT :offset, :length`

// farmedSetsQuery only looks at what somebody has among their best plays. That's
// a small part, and without the beatmaps that give thousands of pp because nobody
// can play them.
const farmedSetsQuery = `
	WITH played AS (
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
	)
	SELECT /*+ MAX_EXECUTION_TIME(3000) JOIN_ORDER(beatmap_pp, beatmaps) */
		beatmaps.beatmapset_id
	FROM beatmap_pp
	JOIN beatmaps FORCE INDEX (PRIMARY) ON beatmaps.beatmap_id = beatmap_pp.beatmap_id
	LEFT JOIN played ON played.beatmap_id = beatmaps.beatmap_id
	WHERE beatmap_pp.mode = :mode AND beatmap_pp.playstyle = :playstyle
		AND ((:usual_mods AND beatmap_pp.is_usual = 1) OR (NOT :usual_mods AND beatmap_pp.mods = :mods))
		AND beatmap_pp.best_plays >= 1
		AND beatmaps.mode = :mode
		AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
		AND (:any_pp OR beatmap_pp.pp BETWEEN :min_pp AND :max_pp)
		AND (:any_stars OR beatmap_pp.stars BETWEEN :min_stars AND :max_stars)
		AND beatmaps.hit_length / CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_length AND :max_length
		AND beatmaps.bpm * CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_bpm AND :max_bpm
		AND (:key_count = 0 OR beatmaps.key_count = :key_count)
		AND (:word_1 = '%' OR beatmaps.search_text LIKE :word_1)
		AND (:word_2 = '%' OR beatmaps.search_text LIKE :word_2)
		AND (:word_3 = '%' OR beatmaps.search_text LIKE :word_3)
		AND (:word_4 = '%' OR beatmaps.search_text LIKE :word_4)
		AND (:word_5 = '%' OR beatmaps.search_text LIKE :word_5)
		AND (:word_6 = '%' OR beatmaps.search_text LIKE :word_6)
		AND (NOT :only_here OR beatmaps.ranked <> beatmaps.bancho_ranked_status)
		AND played.beatmap_id IS NULL
	GROUP BY beatmaps.beatmapset_id
	ORDER BY
		IF(:sort = 'pp', MAX(beatmap_pp.pp), MAX(beatmap_pp.popularity)) DESC,
		beatmaps.beatmapset_id DESC
	LIMIT :offset, :length`

// matchingSetsQuery looks at all beatmaps, but only reads them from
// beatmaps_idx_search. So the key count, which this index doesn't have, comes from
// with_keys, and only if it's asked for: reading it of every beatmap takes longer
// than everything else.
//
// Those that only Akatsuki ranked or loved are sorted by when that was.
const matchingSetsQuery = `
	WITH played AS (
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
	)
	SELECT /*+ MAX_EXECUTION_TIME(3000) JOIN_ORDER(beatmaps, beatmap_pp) */
		beatmaps.beatmapset_id
	FROM beatmaps FORCE INDEX (beatmaps_idx_search)
	LEFT JOIN beatmap_pp FORCE INDEX (beatmap_pp_idx_with_mods, beatmap_pp_idx_with_usual_mods)
		ON beatmap_pp.beatmap_id = beatmaps.beatmap_id AND beatmap_pp.playstyle = :playstyle
		AND ((:usual_mods AND beatmap_pp.is_usual = 1) OR (NOT :usual_mods AND beatmap_pp.mods = :mods))
	LEFT JOIN beatmapset_play_counts sets
		ON :sort = 'plays' AND sets.mode = :mode AND sets.is_loved = :loved
		AND sets.beatmapset_id = beatmaps.beatmapset_id
	LEFT JOIN played ON played.beatmap_id = beatmaps.beatmap_id
	LEFT JOIN beatmaps with_keys
		ON :key_count <> 0 AND with_keys.beatmap_id = beatmaps.beatmap_id
	LEFT JOIN LATERAL (
		SELECT id, status FROM beatmap_status_changes
		WHERE :only_here AND :sort = 'newest' AND beatmap_id = beatmaps.beatmap_id
		ORDER BY id DESC
		LIMIT 1
	) last_change ON last_change.status = beatmaps.ranked
	WHERE beatmaps.mode = :mode
		AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
		AND (beatmap_pp.beatmap_id IS NOT NULL OR :usual_mods)
		AND (:any_pp OR beatmap_pp.pp BETWEEN :min_pp AND :max_pp)
		AND (:any_stars OR beatmap_pp.stars BETWEEN :min_stars AND :max_stars)
		AND beatmaps.hit_length / CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_length AND :max_length
		AND beatmaps.bpm * CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_bpm AND :max_bpm
		AND (:key_count = 0 OR with_keys.key_count = :key_count)
		AND (:word_1 = '%' OR beatmaps.search_text LIKE :word_1)
		AND (:word_2 = '%' OR beatmaps.search_text LIKE :word_2)
		AND (:word_3 = '%' OR beatmaps.search_text LIKE :word_3)
		AND (:word_4 = '%' OR beatmaps.search_text LIKE :word_4)
		AND (:word_5 = '%' OR beatmaps.search_text LIKE :word_5)
		AND (:word_6 = '%' OR beatmaps.search_text LIKE :word_6)
		AND (NOT :only_here OR beatmaps.ranked <> beatmaps.bancho_ranked_status)
		AND played.beatmap_id IS NULL
	GROUP BY beatmaps.beatmapset_id
	ORDER BY
		CASE :sort
			WHEN 'popular' THEN MAX(beatmap_pp.popularity)
			WHEN 'pp' THEN MAX(beatmap_pp.pp)
			WHEN 'plays' THEN MAX(sets.play_count)
			ELSE MAX(last_change.id)
		END DESC,
		beatmaps.beatmapset_id DESC
	LIMIT :offset, :length`

// picksQuery returns the difficulties of these sets that fit, the best one of
// each first: the one that puts the set where it is, and else the one that most
// players farm.
const picksQuery = `
	WITH tagged AS (
		SELECT beatmap_id, SUM(strength) AS strength
		FROM beatmap_tags
		WHERE tag_id IN (:tag_1, :tag_2, :tag_3) AND votes >= 2
			AND beatmap_id IN (SELECT beatmap_id FROM beatmaps WHERE beatmapset_id IN (:sets))
		GROUP BY beatmap_id
		HAVING COUNT(*) = :tag_count
	)
	SELECT /*+ MAX_EXECUTION_TIME(3000) */
		beatmaps.beatmapset_id, sets.play_count, beatmaps.beatmap_id,
		COALESCE(beatmap_pp.mods, 0) AS mods, beatmap_pp.pp, beatmap_pp.stars,
		COALESCE(beatmap_pp.popularity, 0) AS popularity
	FROM beatmaps FORCE INDEX (beatmapset_id)
	JOIN beatmapset_play_counts sets
		ON sets.mode = :mode AND sets.is_loved = :loved AND sets.beatmapset_id = beatmaps.beatmapset_id
	LEFT JOIN beatmap_pp FORCE INDEX (beatmap_pp_idx_with_mods, beatmap_pp_idx_with_usual_mods)
		ON beatmap_pp.beatmap_id = beatmaps.beatmap_id AND beatmap_pp.playstyle = :playstyle
		AND ((:usual_mods AND beatmap_pp.is_usual = 1) OR (NOT :usual_mods AND beatmap_pp.mods = :mods))
	LEFT JOIN tagged ON tagged.beatmap_id = beatmaps.beatmap_id
	LEFT JOIN beatmap_status_changes last_change
		ON :only_here AND :sort = 'newest'
		AND last_change.id = (
			SELECT MAX(id) FROM beatmap_status_changes
			WHERE beatmap_id = beatmaps.beatmap_id
		)
		AND last_change.status = beatmaps.ranked
	WHERE beatmaps.beatmapset_id IN (:sets)
		AND beatmaps.mode = :mode
		AND beatmaps.ranked IN (IF(:loved, 5, 2), IF(:loved, 5, 3))
		AND (:tag_count = 0 OR tagged.beatmap_id IS NOT NULL)
		AND (:sort <> 'pp' OR :word_1 <> '%' OR beatmap_pp.best_plays >= 1)
		AND (beatmap_pp.beatmap_id IS NOT NULL OR :usual_mods)
		AND (:any_pp OR beatmap_pp.pp BETWEEN :min_pp AND :max_pp)
		AND (:any_stars OR beatmap_pp.stars BETWEEN :min_stars AND :max_stars)
		AND beatmaps.hit_length / CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_length AND :max_length
		AND beatmaps.bpm * CASE WHEN beatmap_pp.mods & 64 THEN 1.5 WHEN beatmap_pp.mods & 256 THEN 0.75 ELSE 1 END BETWEEN :min_bpm AND :max_bpm
		AND (:key_count = 0 OR beatmaps.key_count = :key_count)
		AND (:word_1 = '%' OR beatmaps.search_text LIKE :word_1)
		AND (:word_2 = '%' OR beatmaps.search_text LIKE :word_2)
		AND (:word_3 = '%' OR beatmaps.search_text LIKE :word_3)
		AND (:word_4 = '%' OR beatmaps.search_text LIKE :word_4)
		AND (:word_5 = '%' OR beatmaps.search_text LIKE :word_5)
		AND (:word_6 = '%' OR beatmaps.search_text LIKE :word_6)
		AND (NOT :only_here OR beatmaps.ranked <> beatmaps.bancho_ranked_status)
		AND NOT (:not_played_by <> 0 AND :playstyle = 0 AND EXISTS (
			SELECT 1 FROM scores
			WHERE scores.beatmap_md5 = beatmaps.beatmap_md5 AND scores.play_mode = COALESCE(beatmap_pp.mode, :mode)
				AND scores.completed = 3 AND scores.userid = :not_played_by
		))
		AND NOT (:not_played_by <> 0 AND :playstyle = 1 AND EXISTS (
			SELECT 1 FROM scores_relax
			WHERE scores_relax.beatmap_md5 = beatmaps.beatmap_md5 AND scores_relax.play_mode = COALESCE(beatmap_pp.mode, :mode)
				AND scores_relax.completed = 3 AND scores_relax.userid = :not_played_by
		))
		AND NOT (:not_played_by <> 0 AND :playstyle = 2 AND EXISTS (
			SELECT 1 FROM scores_ap
			WHERE scores_ap.beatmap_md5 = beatmaps.beatmap_md5 AND scores_ap.play_mode = COALESCE(beatmap_pp.mode, :mode)
				AND scores_ap.completed = 3 AND scores_ap.userid = :not_played_by
		))
	ORDER BY
		IF(:sort = 'match', tagged.strength, 0) DESC,
		last_change.id DESC,
		IF(:sort = 'pp', beatmap_pp.pp, beatmap_pp.popularity) DESC,
		beatmap_pp.pp DESC, beatmap_pp.stars DESC, beatmaps.beatmap_id`

type foundSet struct {
	ID        int `db:"beatmapset_id"`
	PlayCount int `db:"play_count"`
	pick
}

// difficultiesQuery returns what's shown of the sets that were found. Only
// changes to a status that a beatmap doesn't have on osu! are nominations.
const difficultiesQuery = `
	SELECT beatmaps.beatmap_id, beatmaps.beatmapset_id, beatmaps.song_name,
		beatmaps.file_name, COALESCE(beatmaps.bancho_creator_name, '') AS creator,
		beatmaps.ranked, beatmaps.bancho_ranked_status, without_mods.stars,
		beatmaps.bpm, beatmaps.hit_length, beatmaps.playcount,
		last_change.created_at AS changed_at,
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
		AND beatmaps.ranked <> beatmaps.bancho_ranked_status
	LEFT JOIN users
		ON users.id = last_change.user_id AND users.privileges & 1 = 1
	WHERE beatmaps.beatmapset_id IN (?)
		AND beatmaps.mode = ?
		AND beatmaps.ranked IN (2, 3, 5)
		AND (NOT ? OR beatmaps.ranked <> beatmaps.bancho_ranked_status)
	ORDER BY without_mods.stars, beatmaps.beatmap_id`

type difficultyRow struct {
	BeatmapID    int      `db:"beatmap_id"`
	BeatmapsetID int      `db:"beatmapset_id"`
	SongName     string   `db:"song_name"`
	FileName     string   `db:"file_name"`
	Creator      string   `db:"creator"`
	Status       int      `db:"ranked"`
	OsuStatus    int      `db:"bancho_ranked_status"`
	Stars        *float64 `db:"stars"`
	BPM          int      `db:"bpm"`
	HitLength    int      `db:"hit_length"`
	PlayCount    int      `db:"playcount"`
	nomination
}

// nomination has the columns of who last gave a beatmap a status that it
// doesn't have on osu!. All are null if nobody did.
type nomination struct {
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

// setsQueries returns the queries that find the sets fastest. If the first one
// doesn't fill the page, the next one has to look.
func (s beatmapsetSearch) setsQueries() []string {
	switch {
	case s.TagCount > 0:
		return []string{taggedSetsQuery}
	case s.OnlyHere && s.Sort == "newest":
		return []string{matchingSetsQuery}
	case s.Sort == "newest":
		return []string{newestSetsQuery, matchingSetsQuery}
	case s.Sort == "plays":
		return []string{mostPlayedSetsQuery, matchingSetsQuery}
	case s.Word1 == "%":
		return []string{farmedSetsQuery}
	case s.Sort == "popular":
		// Only what somebody farms is popular, so all of that comes before the rest.
		return []string{farmedSetsQuery, matchingSetsQuery}
	default:
		return []string{matchingSetsQuery}
	}
}

// eitherMods is how the queries choose the rows of beatmap_pp.
const eitherMods = "((:usual_mods AND beatmap_pp.is_usual = 1) OR (NOT :usual_mods AND beatmap_pp.mods = :mods))"

// withoutOtherMods leaves out the half of eitherMods that doesn't apply. MySQL
// would still read its column, which the index for these mods doesn't have, so it
// would look up every row in the table.
func (s beatmapsetSearch) withoutOtherMods(query string) string {
	chosen := "beatmap_pp.mods = :mods"
	if s.UsualMods {
		chosen = "beatmap_pp.is_usual = 1"
	}
	return strings.ReplaceAll(query, eitherMods, chosen)
}

// findSets returns a page of the sets that fit, each with its pick, and whether
// there are more after it.
func findSets(db *sqlx.DB, search beatmapsetSearch) (found []foundSet, hasMore bool, err error) {
	oneMore := search
	oneMore.Length++
	var ids []int
	for _, setsQuery := range search.setsQueries() {
		query, args, err := sqlx.Named(search.withoutOtherMods(setsQuery), oneMore)
		if err != nil {
			return nil, false, err
		}
		ids = nil
		if err := db.Select(&ids, query, args...); err != nil {
			return nil, false, err
		}
		if len(ids) > search.Length {
			break
		}
	}
	if len(ids) == 0 {
		return nil, false, nil
	}
	if hasMore = len(ids) > search.Length; hasMore {
		ids = ids[:search.Length]
	}

	query, args, err := sqlx.Named(search.withoutOtherMods(picksQuery), struct {
		beatmapsetSearch
		Sets []int `db:"sets"`
	}{search, ids})
	if err != nil {
		return nil, false, err
	}
	query, args, err = sqlx.In(query, args...)
	if err != nil {
		return nil, false, err
	}
	var fitting []foundSet
	if err := db.Select(&fitting, query, args...); err != nil {
		return nil, false, err
	}
	best := map[int]foundSet{}
	for _, set := range fitting {
		if _, isWorse := best[set.ID]; !isWorse {
			best[set.ID] = set
		}
	}
	for _, id := range ids {
		// One can stop fitting between the two queries.
		if set, ok := best[id]; ok {
			found = append(found, set)
		}
	}
	return found, hasMore, nil
}

// searchBeatmapsets returns a page of the sets that fit, and whether there are more after it.
func searchBeatmapsets(db *sqlx.DB, search beatmapsetSearch) (sets []foundBeatmapset, hasMore bool, err error) {
	found, hasMore, err := findSets(db, search)
	if err != nil {
		return nil, false, err
	}
	if len(found) == 0 {
		return []foundBeatmapset{}, hasMore, nil
	}

	ids := make([]int, len(found))
	for i, set := range found {
		ids[i] = set.ID
	}
	query, args, err := sqlx.In(difficultiesQuery, ids, search.Mode, search.OnlyHere)
	if err != nil {
		return nil, false, err
	}
	var rows []difficultyRow
	if err := db.Select(&rows, query, args...); err != nil {
		return nil, false, err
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
		return nil, false, err
	}

	sets = make([]foundBeatmapset, 0, len(found))
	for _, set := range found {
		// One can lose its status between the queries.
		if rows := difficulties[set.ID]; len(rows) > 0 {
			found := set.with(rows)
			if found.Pick.Tags = tags[set.BeatmapID]; found.Pick.Tags == nil {
				found.Pick.Tags = []tagOfBeatmap{}
			}
			sets = append(sets, found)
		}
	}
	return sets, hasMore, nil
}

func (set foundSet) with(rows []difficultyRow) foundBeatmapset {
	named := rows[0]
	r := foundBeatmapset{ID: set.ID, PlayCount: set.PlayCount, Pick: set.pick, Difficulties: make([]foundDifficulty, 0, len(rows))}
	for _, row := range rows {
		// Some sets have several songs. The first upload names it.
		if row.BeatmapID < named.BeatmapID {
			named = row
		}
		if row.BeatmapID == set.BeatmapID {
			r.NominatedBy, r.NominatedAt = row.by(), row.ChangedAt
		}
		_, _, name := splitSongName(row.SongName, row.FileName)
		r.Difficulties = append(r.Difficulties, foundDifficulty{
			BeatmapID: row.BeatmapID, Name: name, Stars: row.Stars, Status: row.Status, OsuStatus: row.OsuStatus,
			BPM: row.BPM, HitLength: row.HitLength, PlayCount: row.PlayCount,
		})
	}
	r.Artist, r.Title, _ = splitSongName(named.SongName, named.FileName)
	r.Creator = named.Creator
	return r
}

// notInFileNames are the characters that Windows doesn't allow in the name of a file.
const notInFileNames = `:\/*<>?"|`

// splitSongName returns the parts of "Artist - Title [Difficulty]". A title and
// a difficulty can have brackets too, so it looks where the name of the file,
// "Artist - Title (Creator) [Difficulty].osu", starts to differ, other than by
// characters that it can't have. Some beatmaps have none. Then the last bracket
// decides.
func splitSongName(songName, fileName string) (artist, title, difficulty string) {
	end := 0
	for inFile := 0; end < len(songName); end++ {
		if inFile < len(fileName) && songName[end] == fileName[inFile] {
			inFile++
		} else if !strings.ContainsRune(notInFileNames, rune(songName[end])) {
			fileName = fileName[inFile:]
			break
		}
	}
	if end == 0 || !strings.HasPrefix(songName[end:], "[") || !strings.HasPrefix(fileName, "(") {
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
	if keys := query("keys"); keys != "" {
		var err error
		if s.KeyCount, err = strconv.Atoi(keys); err != nil || s.KeyCount < 1 || s.KeyCount > 18 || s.Mode != 3 {
			return s, common.Refuse(400, "wrong_keys", "The keys have to be from 1 to 18, and only mania has them.")
		}
	}
	for i, tag := range strings.FieldsFunc(query("tags"), func(c rune) bool { return c == ',' }) {
		id, err := strconv.Atoi(tag)
		if err != nil || id < 1 || i >= 3 {
			return s, common.Refuse(400, "wrong_tags", "The tags have to be the ids of at most three.")
		}
		if id == s.Tag1 || id == s.Tag2 {
			continue
		}
		*[]*int{&s.Tag1, &s.Tag2, &s.Tag3}[s.TagCount] = id
		s.TagCount++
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
		if s.TagCount == 0 {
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
	return fmt.Sprintf("api:beatmapset_search_page:%+v", s)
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
	resp.Beatmapsets, resp.HasMore, err = searchBeatmapsets(md.DB, search)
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
