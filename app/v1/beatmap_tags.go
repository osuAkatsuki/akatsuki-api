package v1

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
	"golang.org/x/sync/singleflight"
	"gopkg.in/redis.v5"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

// fewestTagVotes is how many players have to give a beatmap a tag before it
// counts. With only one, it's an opinion.
const fewestTagVotes = 2

// beatmapTag is one of osu!'s tags for what a beatmap is like. Players on osu!
// vote for them after playing it.
type beatmapTag struct {
	ID int `json:"id" db:"id"`
	// Name starts with its group, such as "skillset/tech".
	Name        string `json:"name" db:"name"`
	Description string `json:"description" db:"description"`
	// Beatmaps is how many ranked and loved ones have it.
	Beatmaps int `json:"beatmaps" db:"beatmaps"`
}

// tagsQuery finds the tags of a mode that at least one beatmap has.
const tagsQuery = `
	SELECT osu_tags.id, osu_tags.name, osu_tags.description, COUNT(*) AS beatmaps
	FROM osu_tags
	JOIN beatmap_tags ON beatmap_tags.tag_id = osu_tags.id AND beatmap_tags.votes >= ?
	JOIN beatmaps ON beatmaps.beatmap_id = beatmap_tags.beatmap_id
	WHERE beatmaps.mode = ? AND beatmaps.ranked IN (2, 3, 5)
	GROUP BY osu_tags.id
	ORDER BY beatmaps DESC, osu_tags.id`

func tagsOfMode(db *sqlx.DB, mode int) ([]beatmapTag, error) {
	tags := []beatmapTag{}
	return tags, db.Select(&tags, tagsQuery, fewestTagVotes, mode)
}

// tagsLifetime is how long the counts are remembered. They only change when tags
// are imported, or when a beatmap is ranked, loved or unranked.
const tagsLifetime = time.Hour

var tagsBeingRead singleflight.Group

// rememberedTagsOfMode reads the tags from redis, or counts them if they aren't
// there. Counting takes MySQL half a second, so requests that come in meanwhile
// wait for that answer, also while redis is down.
func rememberedTagsOfMode(r *redis.Client, db *sqlx.DB, mode int) ([]beatmapTag, error) {
	tags, err, _ := tagsBeingRead.Do(strconv.Itoa(mode), func() (any, error) {
		key := fmt.Sprintf("api:beatmap_tags:%d", mode)
		var tags []beatmapTag
		if cached, err := r.Get(key).Bytes(); err == nil && json.Unmarshal(cached, &tags) == nil {
			return tags, nil
		}
		tags, err := tagsOfMode(db, mode)
		if err != nil {
			return nil, err
		}
		if answer, err := json.Marshal(tags); err == nil {
			r.Set(key, answer, tagsLifetime)
		}
		return tags, nil
	})
	if err != nil {
		return nil, err
	}
	return tags.([]beatmapTag), nil
}

type beatmapTagsResponse struct {
	common.ResponseBase
	Tags []beatmapTag `json:"tags"`
}

// BeatmapTagsGET returns the tags that beatmaps of a mode can be searched by,
// the most common ones first.
func BeatmapTagsGET(md common.MethodData) common.CodeMessager {
	mode := common.Int(md.Query("mode"))
	if mode < 0 || mode > 3 {
		return common.Refuse(400, "wrong_mode", "The mode has to be from 0 to 3.")
	}
	tags, err := rememberedTagsOfMode(md.R, md.DB, mode)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return beatmapTagsResponse{ResponseBase: common.ResponseBase{Code: 200}, Tags: tags}
}

// tagOfBeatmap is a tag that a difficulty has.
type tagOfBeatmap struct {
	ID    int    `json:"id" db:"id"`
	Name  string `json:"name" db:"name"`
	Votes int    `json:"votes" db:"votes"`
}

// tagsOfBeatmapsQuery returns those that fit each beatmap best first.
const tagsOfBeatmapsQuery = `
	SELECT beatmap_tags.beatmap_id, osu_tags.id, osu_tags.name, beatmap_tags.votes
	FROM beatmap_tags
	JOIN osu_tags ON osu_tags.id = beatmap_tags.tag_id
	WHERE beatmap_tags.beatmap_id IN (?) AND beatmap_tags.votes >= ?
	ORDER BY beatmap_tags.votes DESC, osu_tags.id`

func tagsOfBeatmaps(db *sqlx.DB, beatmapIDs []int) (map[int][]tagOfBeatmap, error) {
	query, args, err := sqlx.In(tagsOfBeatmapsQuery, beatmapIDs, fewestTagVotes)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		BeatmapID int `db:"beatmap_id"`
		tagOfBeatmap
	}
	if err := db.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	tags := map[int][]tagOfBeatmap{}
	for _, row := range rows {
		tags[row.BeatmapID] = append(tags[row.BeatmapID], row.tagOfBeatmap)
	}
	return tags, nil
}
