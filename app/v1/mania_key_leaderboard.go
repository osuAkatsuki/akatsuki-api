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

// onManiaKeyLeaderboard selects who is on the leaderboards of 4K and 7K, and needs the time that activeOnLeaderboard ago
// was. Who has more pp is ahead, or the lower id if it's the same.
const onManiaKeyLeaderboard = `
	FROM user_mania_key_stats stats
	INNER JOIN users ON users.id = stats.user_id
	INNER JOIN user_stats mania ON mania.user_id = stats.user_id AND mania.mode = 3
	WHERE stats.pp > 0 AND mania.latest_pp_awarded > ? AND (users.privileges & 3) = 3`

type maniaKeyPlayer struct {
	ID         int               `json:"id"`
	Username   string            `json:"username"`
	Country    string            `json:"country"`
	Privileges uint64            `json:"privileges"`
	PP         int               `json:"pp"`
	Accuracy   float64           `json:"accuracy" db:"avg_accuracy"`
	AvatarURLs common.AvatarURLs `json:"avatar_urls" db:"avatar_upload_id"`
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

	err := md.DB.Select(&users, `
		SELECT users.id, users.username, users.country, users.privileges, stats.pp, stats.avg_accuracy,
			users.avatar_upload_id`+
		onManiaKeyLeaderboard+`
			AND stats.key_count = ? AND (? = '' OR users.country = ?)
		ORDER BY stats.pp DESC, stats.user_id
		LIMIT ?, ?`,
		time.Now().Add(-activeOnLeaderboard).Unix(), keys, country, country,
		(page-1)*maniaKeyPlayersPerPage, maniaKeyPlayersPerPage)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return maniaKeyLeaderboardResponse{common.ResponseBase{Code: 200}, users}
}

// maniaKeyRank is a player's place among those on the leaderboard of a key count, and among those of their country.
type maniaKeyRank struct {
	KeyCount    int `json:"key_count" db:"key_count"`
	GlobalRank  int `json:"global_rank" db:"global_rank"`
	CountryRank int `json:"country_rank" db:"country_rank"`
}

// queryManiaKeyRanks returns the ranks of a player for 4 and for 7 keys, without those that they have none for.
func queryManiaKeyRanks(md common.MethodData, userID int) ([]maniaKeyRank, error) {
	ranks := []maniaKeyRank{}
	activeSince := time.Now().Add(-activeOnLeaderboard).Unix()
	err := md.DB.Select(&ranks, `
		SELECT player.key_count, COUNT(ahead.id) + 1 AS global_rank,
			COUNT(IF(ahead.country = player.country, 1, NULL)) + 1 AS country_rank
		FROM (SELECT users.id, users.country, stats.key_count, stats.pp`+onManiaKeyLeaderboard+`
			AND stats.user_id = ?) player
		LEFT JOIN (SELECT users.id, users.country, stats.key_count, stats.pp`+onManiaKeyLeaderboard+`) ahead
			ON ahead.key_count = player.key_count
			AND (ahead.pp > player.pp OR (ahead.pp = player.pp AND ahead.id < player.id))
		GROUP BY player.key_count
		ORDER BY player.key_count`, activeSince, userID, activeSince)
	if err != nil {
		return []maniaKeyRank{}, err
	}
	return ranks, nil
}
