package v1

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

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
	// Status is 0 for unranked, 2 ranked, 3 approved, 4 qualified and 5 loved.
	Status int `json:"status"`
	// OsuStatus is -1 if osu! no longer has it.
	OsuStatus int `json:"osu_status"`
	// NominatedBy is who last gave it a status that it doesn't have on osu!.
	// It's null if nobody did, or if their profile is hidden.
	NominatedBy *nominator `json:"nominated_by"`
	// NominatedAt can also be null because the time wasn't recorded.
	NominatedAt *time.Time `json:"nominated_at"`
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
		RankedStatus     int
		ChildrenBeatmaps []serviceBeatmap
		LastUpdate       string
		Artist           string
		Title            string
		Creator          string
		Source           string
		HasVideo         bool
	}
)

func (set *serviceBeatmapset) has(beatmapID int) bool {
	for _, b := range set.ChildrenBeatmaps {
		if b.BeatmapID == beatmapID {
			return true
		}
	}
	return false
}

var errBeatmapNotFound = common.Refuse(404, "not_found", "Beatmap could not be found.")

// BeatmapsetGET returns the beatmapset that a beatmap belongs to.
func BeatmapsetGET(md common.MethodData) common.CodeMessager {
	beatmapID, err := strconv.Atoi(md.Query("beatmap_id"))
	if err != nil {
		return ErrMissingField("beatmap_id")
	}
	setID, err := savedSetID(md.DB, beatmapID)
	if err != nil {
		md.Err(err)
		return Err500
	}
	set, err := findBeatmapset(beatmapID, setID)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if set == nil {
		return errBeatmapNotFound
	}

	saved, err := savedBeatmaps(md.DB, set.ChildrenBeatmaps)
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
		r.Difficulties = append(r.Difficulties, newSetDifficulty(b, saved[b.BeatmapID], statusFromOsu(set.RankedStatus)))
	}
	sort.SliceStable(r.Difficulties, func(i, j int) bool {
		a, b := r.Difficulties[i], r.Difficulties[j]
		return a.Mode < b.Mode || a.Mode == b.Mode && a.Stars < b.Stars
	})
	return r
}

// savedSetID returns 0 if nobody has looked up the beatmap yet.
func savedSetID(db *sqlx.DB, beatmapID int) (int, error) {
	var id int
	err := db.Get(&id, "SELECT beatmapset_id FROM beatmaps WHERE beatmap_id = ?", beatmapID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// findBeatmapset returns nil if osu! has no such beatmap. Knowing its set already, from savedSetID, saves a question
// that the beatmaps service often has to pass on, which takes as long as the one for the set.
func findBeatmapset(beatmapID, savedSetID int) (*serviceBeatmapset, error) {
	if savedSetID > 0 {
		set, err := askForBeatmapset(savedSetID)
		if err != nil {
			return nil, err
		}
		if set != nil && set.has(beatmapID) {
			return set, nil
		}
	}

	var beatmap serviceBeatmap
	if found, err := askBeatmapsService("b", beatmapID, &beatmap); err != nil || !found || beatmap.ParentSetID == 0 {
		return nil, err
	}
	return askForBeatmapset(beatmap.ParentSetID)
}

// newSetDifficulty also takes what we saved about it, or nil if we haven't. Then
// it has the status of its set on osu!, which is the one we'd save.
func newSetDifficulty(b serviceBeatmap, saved *savedBeatmap, setStatus int) setDifficulty {
	d := setDifficulty{
		BeatmapID: b.BeatmapID, MD5: b.FileMD5, Name: b.DiffName, Mode: b.Mode, Stars: b.DifficultyRating,
		BPM: b.BPM, AR: b.AR, OD: b.OD, CS: b.CS, HP: b.HP, Length: b.TotalLength, HitLength: b.HitLength,
		MaxCombo: b.MaxCombo, Status: setStatus, OsuStatus: setStatus,
	}
	if saved == nil {
		return d
	}
	d.Status, d.OsuStatus = saved.Status, saved.OsuStatus
	d.NominatedBy, d.NominatedAt = saved.by(), saved.ChangedAt
	// Plays of an older version don't count.
	if saved.MD5 == b.FileMD5 {
		d.PlayCount, d.PassCount = saved.PlayCount, saved.PassCount
	}
	return d
}

// statusFromOsu returns our number for a status in osu!'s API, where all below
// ranked are negative or 0.
func statusFromOsu(status int) int {
	if status <= 0 {
		return 0
	}
	return status + 1
}

// savedBeatmap is what only we know about a beatmap.
type savedBeatmap struct {
	BeatmapID int    `db:"beatmap_id"`
	MD5       string `db:"beatmap_md5"`
	PlayCount int    `db:"playcount"`
	PassCount int    `db:"passcount"`
	Status    int    `db:"ranked"`
	OsuStatus int    `db:"bancho_ranked_status"`
	nomination
}

// savedBeatmapsQuery only returns the last change of a status that the beatmap
// doesn't have on osu!. The others aren't nominations.
const savedBeatmapsQuery = `
	SELECT beatmaps.beatmap_id, beatmaps.beatmap_md5, beatmaps.playcount, beatmaps.passcount,
		beatmaps.ranked, beatmaps.bancho_ranked_status,
		last_change.created_at AS changed_at,
		users.id AS nominator_id, users.username AS nominator_name
	FROM beatmaps
	LEFT JOIN beatmap_status_changes last_change
		ON last_change.id = (
			SELECT MAX(id) FROM beatmap_status_changes
			WHERE beatmap_id = beatmaps.beatmap_id
		)
		AND last_change.status = beatmaps.ranked
		AND beatmaps.ranked <> beatmaps.bancho_ranked_status
	LEFT JOIN users
		ON users.id = last_change.user_id AND users.privileges & 1 = 1
	WHERE beatmaps.beatmap_id IN (?)`

// savedBeatmaps returns them by ID. Those that nobody has looked up yet are missing.
func savedBeatmaps(db *sqlx.DB, beatmaps []serviceBeatmap) (map[int]*savedBeatmap, error) {
	saved := make(map[int]*savedBeatmap, len(beatmaps))
	if len(beatmaps) == 0 {
		return saved, nil
	}
	ids := make([]int, len(beatmaps))
	for i, b := range beatmaps {
		ids[i] = b.BeatmapID
	}
	query, args, err := sqlx.In(savedBeatmapsQuery, ids)
	if err != nil {
		return nil, err
	}
	var rows []savedBeatmap
	if err := db.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	for i := range rows {
		saved[rows[i].BeatmapID] = &rows[i]
	}
	return saved, nil
}

// askForBeatmapset returns nil if there is no such beatmapset.
func askForBeatmapset(id int) (*serviceBeatmapset, error) {
	var set serviceBeatmapset
	if found, err := askBeatmapsService("s", id, &set); err != nil || !found || set.SetID == 0 {
		return nil, err
	}
	return &set, nil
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
