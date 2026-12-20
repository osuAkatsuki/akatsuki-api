package v1

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"

	"github.com/jmoiron/sqlx"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

type setDifficulty struct {
	BeatmapID int     `json:"beatmap_id"`
	MD5       string  `json:"md5"`
	Name      string  `json:"name"`
	Mode      int     `json:"mode"`
	Stars     float64 `json:"stars"`
	BPM       float64 `json:"bpm"`
	AR        float64 `json:"ar"`
	OD        float64 `json:"od"`
	CS        float64 `json:"cs"`
	HP        float64 `json:"hp"`
	Length    int     `json:"length"`
	HitLength int     `json:"hit_length"`
	MaxCombo  int     `json:"max_combo"`
	PlayCount int     `json:"play_count"`
	PassCount int     `json:"pass_count"`
}

type beatmapsetResponse struct {
	common.ResponseBase
	ID       int    `json:"id"`
	Artist   string `json:"artist"`
	Title    string `json:"title"`
	Creator  string `json:"creator"`
	Source   string `json:"source"`
	HasVideo bool   `json:"has_video"`
	// UpdatedAt tells browsers to load the cover again after it was changed.
	UpdatedAt string `json:"updated_at"`
	// Difficulties are sorted by mode, and from easy to hard.
	Difficulties []setDifficulty `json:"difficulties"`
}

// What the beatmaps service returns.
type (
	serviceBeatmap struct {
		BeatmapID        int
		ParentSetID      int
		DiffName         string
		FileMD5          string
		Mode             int
		BPM              float64
		AR               float64
		OD               float64
		CS               float64
		HP               float64
		TotalLength      int
		HitLength        int
		MaxCombo         int
		DifficultyRating float64
	}
	serviceBeatmapset struct {
		SetID            int
		ChildrenBeatmaps []serviceBeatmap
		LastUpdate       string
		Artist           string
		Title            string
		Creator          string
		Source           string
		HasVideo         bool
	}
)

var errBeatmapNotFound = common.Refuse(404, "not_found", "Beatmap could not be found.")

// BeatmapsetGET returns the beatmapset that a beatmap belongs to.
func BeatmapsetGET(md common.MethodData) common.CodeMessager {
	beatmapID, err := strconv.Atoi(md.Query("beatmap_id"))
	if err != nil {
		return ErrMissingField("beatmap_id")
	}
	var beatmap serviceBeatmap
	if found, err := askBeatmapsService("b", beatmapID, &beatmap); err != nil {
		md.Err(err)
		return Err500
	} else if !found || beatmap.ParentSetID == 0 {
		return errBeatmapNotFound
	}
	var set serviceBeatmapset
	if found, err := askBeatmapsService("s", beatmap.ParentSetID, &set); err != nil {
		md.Err(err)
		return Err500
	} else if !found || set.SetID == 0 {
		return errBeatmapNotFound
	}

	plays, err := countPlays(md.DB, set.ChildrenBeatmaps)
	if err != nil {
		md.Err(err)
		return Err500
	}
	r := beatmapsetResponse{
		ResponseBase: common.ResponseBase{Code: 200},
		ID:           set.SetID, Artist: set.Artist, Title: set.Title, Creator: set.Creator,
		Source: set.Source, HasVideo: set.HasVideo, UpdatedAt: set.LastUpdate,
		Difficulties: make([]setDifficulty, 0, len(set.ChildrenBeatmaps)),
	}
	for _, b := range set.ChildrenBeatmaps {
		r.Difficulties = append(r.Difficulties, setDifficulty{
			BeatmapID: b.BeatmapID, MD5: b.FileMD5, Name: b.DiffName, Mode: b.Mode, Stars: b.DifficultyRating,
			BPM: b.BPM, AR: b.AR, OD: b.OD, CS: b.CS, HP: b.HP, Length: b.TotalLength, HitLength: b.HitLength,
			MaxCombo: b.MaxCombo, PlayCount: plays[b.FileMD5].PlayCount, PassCount: plays[b.FileMD5].PassCount,
		})
	}
	sort.SliceStable(r.Difficulties, func(i, j int) bool {
		a, b := r.Difficulties[i], r.Difficulties[j]
		return a.Mode < b.Mode || a.Mode == b.Mode && a.Stars < b.Stars
	})
	return r
}

type playCounts struct {
	MD5       string `db:"beatmap_md5"`
	PlayCount int    `db:"playcount"`
	PassCount int    `db:"passcount"`
}

// countPlays returns the plays on our server by MD5. Maps that nobody has played yet are missing.
func countPlays(db *sqlx.DB, beatmaps []serviceBeatmap) (map[string]playCounts, error) {
	counts := make(map[string]playCounts, len(beatmaps))
	if len(beatmaps) == 0 {
		return counts, nil
	}
	hashes := make([]string, len(beatmaps))
	for i, b := range beatmaps {
		hashes[i] = b.FileMD5
	}
	query, args, err := sqlx.In("SELECT beatmap_md5, playcount, passcount FROM beatmaps WHERE beatmap_md5 IN (?)", hashes)
	if err != nil {
		return nil, err
	}
	var rows []playCounts
	if err := db.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.MD5] = row
	}
	return counts, nil
}

// askBeatmapsService returns false if there is no such beatmap ("b") or beatmapset ("s").
func askBeatmapsService(kind string, id int, answer interface{}) (bool, error) {
	address, err := url.JoinPath(common.GetSettings().BEATMAPS_SERVICE_BASE_URL, "public/api", kind, strconv.Itoa(id))
	if err != nil {
		return false, err
	}
	response, err := outsideServices.Get(address)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
		return true, json.NewDecoder(response.Body).Decode(answer)
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("the beatmaps service answered with status %d", response.StatusCode)
	}
}
