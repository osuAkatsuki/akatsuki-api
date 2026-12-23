package v1

import (
	"time"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

const (
	maniaKeyPlayersPerPage = 50
	// Far more than there are, and few enough that the offset fits in a number.
	maxManiaKeyPages = 10000
	// Like the leaderboard of all mania players, this one leaves out who hasn't gained pp in mania for this long.
	activeOnLeaderboard = 60 * 24 * time.Hour
)

type maniaKeyPlayer struct {
	ID         int     `json:"id"`
	Username   string  `json:"username"`
	Country    string  `json:"country"`
	Privileges uint64  `json:"privileges"`
	PP         int     `json:"pp"`
	Accuracy   float64 `json:"accuracy" db:"avg_accuracy"`
}

type maniaKeyLeaderboardResponse struct {
	common.ResponseBase
	Users []maniaKeyPlayer `json:"users"`
}

// ManiaKeyLeaderboardGET is /api/v1/leaderboard/mania?keys=&country=&p=, the players with the most pp from ranked mania
// beatmaps with 4 or with 7 keys. Converted beatmaps count towards neither.
func ManiaKeyLeaderboardGET(md common.MethodData) common.CodeMessager {
	keys := common.Int(md.Query("keys"))
	if keys != 4 && keys != 7 {
		return common.SimpleResponse(400, "invalid keys")
	}
	page := 1
	if md.Query("p") != "" {
		page = common.Int(md.Query("p"))
	}
	if page < 1 || page > maxManiaKeyPages {
		return common.SimpleResponse(400, "invalid page")
	}
	country := md.Query("country")
	users := []maniaKeyPlayer{}
	if !isASCII(country) { // MySQL can't compare the column with anything else.
		return maniaKeyLeaderboardResponse{common.ResponseBase{Code: 200}, users}
	}

	// By id among those with the same pp, so that nobody is on two pages.
	err := md.DB.Select(&users, `
		SELECT users.id, users.username, users.country, users.privileges, stats.pp, stats.avg_accuracy
		FROM user_mania_key_stats stats
		INNER JOIN users ON users.id = stats.user_id
		INNER JOIN user_stats mania ON mania.user_id = stats.user_id AND mania.mode = 3
		WHERE stats.key_count = ? AND stats.pp > 0 AND mania.latest_pp_awarded > ?
			AND (users.privileges & 3) = 3 AND (? = '' OR users.country = ?)
		ORDER BY stats.pp DESC, stats.user_id
		LIMIT ?, ?`,
		keys, time.Now().Add(-activeOnLeaderboard).Unix(), country, country,
		(page-1)*maniaKeyPlayersPerPage, maniaKeyPlayersPerPage)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return maniaKeyLeaderboardResponse{common.ResponseBase{Code: 200}, users}
}
