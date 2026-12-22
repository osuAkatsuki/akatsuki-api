package v1

import (
	"time"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

// beatmapsetStatusChange is a beatmap set of which a player gave at least one
// difficulty a status.
type beatmapsetStatusChange struct {
	BeatmapsetID int `json:"beatmapset_id" db:"beatmapset_id"`
	// BeatmapID and SongName are those of one of the difficulties.
	BeatmapID int    `json:"beatmap_id" db:"beatmap_id"`
	SongName  string `json:"song_name" db:"song_name"`
	// Difficulties is how many of them got the status.
	Difficulties int `json:"difficulties" db:"difficulties"`
	Status       int `json:"status" db:"status"`
	// ChangedAt is when the last of them got it. It's missing for the changes
	// whose time wasn't recorded.
	ChangedAt *time.Time `json:"changed_at" db:"changed_at"`
}

type beatmapsetStatusCount struct {
	Status      int `json:"status" db:"status"`
	Beatmapsets int `json:"beatmapsets" db:"beatmapsets"`
}

type userBeatmapStatusChangesResponse struct {
	common.ResponseBase
	// Counts has how many sets got each status, without those that none got.
	Counts  []beatmapsetStatusCount  `json:"counts"`
	Changes []beatmapsetStatusChange `json:"changes"`
}

// UserBeatmapStatusChangesGET returns the beatmap sets that a player ranked,
// loved or unranked on Akatsuki, newest first. A difficulty can change many
// times, and only counts for who gave it the status that it has now. Nobody
// did if it lost that status since.
func UserBeatmapStatusChangesGET(md common.MethodData) common.CodeMessager {
	userID := common.Int(md.Query("id"))
	if response := checkProfileVisibility(md, "users.id = ?", userID); response != nil {
		return response
	}

	resp := userBeatmapStatusChangesResponse{
		Counts:  []beatmapsetStatusCount{},
		Changes: []beatmapsetStatusChange{},
	}
	err := md.DB.Select(&resp.Counts, `
		SELECT beatmap_status_changes.status,
			COUNT(DISTINCT beatmaps.beatmapset_id) AS beatmapsets
		FROM beatmap_status_changes
		INNER JOIN beatmaps ON beatmaps.beatmap_id = beatmap_status_changes.beatmap_id
		WHERE beatmap_status_changes.user_id = ?
			AND beatmap_status_changes.status = beatmaps.ranked
			AND NOT EXISTS (
				SELECT 1 FROM beatmap_status_changes later
				WHERE later.beatmap_id = beatmap_status_changes.beatmap_id
				AND later.id > beatmap_status_changes.id
			)
		GROUP BY beatmap_status_changes.status
		ORDER BY beatmap_status_changes.status`, userID)
	if err != nil {
		md.Err(err)
		return Err500
	}

	err = md.DB.Select(&resp.Changes, `
		SELECT beatmaps.beatmapset_id,
			ANY_VALUE(beatmaps.beatmap_id) AS beatmap_id,
			ANY_VALUE(beatmaps.song_name) AS song_name,
			COUNT(*) AS difficulties,
			beatmap_status_changes.status,
			MAX(beatmap_status_changes.created_at) AS changed_at
		FROM beatmap_status_changes
		INNER JOIN beatmaps ON beatmaps.beatmap_id = beatmap_status_changes.beatmap_id
		WHERE beatmap_status_changes.user_id = ?
			AND beatmap_status_changes.status = beatmaps.ranked
			AND NOT EXISTS (
				SELECT 1 FROM beatmap_status_changes later
				WHERE later.beatmap_id = beatmap_status_changes.beatmap_id
				AND later.id > beatmap_status_changes.id
			)
		GROUP BY beatmaps.beatmapset_id, beatmap_status_changes.status
		ORDER BY MAX(beatmap_status_changes.id) DESC
		`+common.Paginate(md.Query("p"), md.Query("l"), 100), userID)
	if err != nil {
		md.Err(err)
		return Err500
	}
	resp.Code = 200
	return resp
}
