package v1

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

const (
	topPlaysPerPage = 50
	// The further down, the more plays have to be skipped that don't count.
	maxTopPlaysPages = 10
	// How many plays are skipped depends on the data, so MySQL gives up after 5 seconds.
	topPlaysTimeLimit = "/*+ MAX_EXECUTION_TIME(5000) */"
)

// filterableMods are those that top plays can be asked for with: NF, EZ, HD, HR, DT, HT, FL and FI. Nightcore also
// has the bit of DT. A play's other mods, such as Sudden Death, don't matter.
const filterableMods = 1<<0 | 1<<1 | 1<<3 | 1<<4 | 1<<6 | 1<<8 | 1<<10 | 1<<20

// areMods says whether a play with these bits is one of those that are asked for with mods.
func areMods(bits, mods int) bool {
	return bits&filterableMods == mods
}

type topPlay struct {
	userScore
	User topPlayUser `json:"user"`
}

type topPlayUser struct {
	ID         int    `json:"id"`
	Username   string `json:"username"`
	Country    string `json:"country"`
	Privileges uint64 `json:"privileges"`
}

type topPlaysResponse struct {
	common.ResponseBase
	Scores []topPlay `json:"scores"`
}

// TopPlaysGET is /api/v1/scores/top?mode=&rx=&mods=&p=, the plays of all players with the most pp. With mods, it's
// those with exactly these, and with none for 0.
func TopPlaysGET(md common.MethodData) common.CodeMessager {
	kind, ok := topPlaysKind(common.Int(md.Query("mode")), common.Int(md.Query("rx")))
	if !ok {
		return common.SimpleResponse(400, "invalid mode")
	}
	page := 1
	if md.Query("p") != "" {
		page = common.Int(md.Query("p"))
	}
	if page < 1 || page > maxTopPlaysPages {
		return common.SimpleResponse(400, "invalid page")
	}

	var ids []int64
	var err error
	if md.Query("mods") == "" {
		ids, err = queryTopPlays(md, kind, page)
	} else {
		mods, parseErr := strconv.Atoi(md.Query("mods"))
		if parseErr != nil || mods&^filterableMods != 0 {
			return common.SimpleResponse(400, "invalid mods")
		}
		ids, err = queryTopPlaysWithMods(md, kind, mods, page)
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	plays, err := queryPlays(md, kind.table, ids)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return topPlaysResponse{common.ResponseBase{Code: 200}, plays}
}

type playsKind struct {
	table string
	mode  int
}

// topPlaysKind returns false if nobody can play the mode like that: Autopilot is only for osu!, and mania has no Relax.
func topPlaysKind(mode, rx int) (playsKind, bool) {
	switch {
	case rx == 0 && mode >= 0 && mode <= 3:
		return playsKind{"scores", mode}, true
	case rx == 1 && mode >= 0 && mode <= 2:
		return playsKind{"scores_relax", mode}, true
	case rx == 2 && mode == 0:
		return playsKind{"scores_ap", mode}, true
	}
	return playsKind{}, false
}

// playsOrder is the one of both indexes for top plays, read from the end. MySQL sorts all of the plays if it's asked for
// any other order, even among those with the same pp.
const playsOrder = "pp DESC, userid DESC, id DESC"

func queryTopPlays(md common.MethodData, kind playsKind, page int) ([]int64, error) {
	return queryPageOfPlays(md, []string{bestPlays(kind, "idx_top_plays", "", page)}, page)
}

func queryTopPlaysWithMods(md common.MethodData, kind playsKind, mods int, page int) ([]int64, error) {
	// Grouped by all columns that the index begins with, as MySQL then skips from one to the next. For DISTINCT, it
	// reads all plays of the mode.
	var played []int
	err := md.DB.Select(&played, fmt.Sprintf(`
		SELECT %[2]s mods FROM %[1]s FORCE INDEX (%[1]s_idx_top_plays_by_mods)
		WHERE play_mode = ? AND completed = 3
		GROUP BY play_mode, completed, mods`, kind.table, topPlaysTimeLimit), kind.mode)
	if err != nil {
		return nil, err
	}
	var best []string
	for _, bits := range played {
		if areMods(bits, mods) {
			best = append(best, bestPlays(kind, "idx_top_plays_by_mods", fmt.Sprintf("AND best.mods = %d", bits), page))
		}
	}
	if len(best) == 0 {
		return nil, nil
	}
	return queryPageOfPlays(md, best, page)
}

// bestPlays selects the plays with the most pp, as many as there are up to the end of a page. MySQL would rather sort
// all plays of the mode, so the index and the order of the joins are given.
func bestPlays(kind playsKind, index string, condition string, page int) string {
	return fmt.Sprintf(`(
		SELECT best.id, best.userid, best.pp
		FROM %[1]s best FORCE INDEX (%[1]s_%[2]s)
		STRAIGHT_JOIN users ON users.id = best.userid AND (users.privileges & 3) = 3
		STRAIGHT_JOIN %[1]s play ON play.id = best.id
		STRAIGHT_JOIN beatmaps ON beatmaps.beatmap_md5 = play.beatmap_md5 AND beatmaps.ranked IN (2, 3)
		WHERE best.play_mode = %[3]d AND best.completed = 3 AND best.pp > 0 %[4]s
		ORDER BY best.pp DESC, best.userid DESC, best.id DESC
		LIMIT %[5]d)`, kind.table, index, kind.mode, condition, page*topPlaysPerPage)
}

func queryPageOfPlays(md common.MethodData, best []string, page int) ([]int64, error) {
	var ids []int64
	err := md.DB.Select(&ids, fmt.Sprintf("SELECT %s id FROM (%s) plays ORDER BY %s LIMIT ?, ?",
		topPlaysTimeLimit, strings.Join(best, " UNION ALL "), playsOrder), (page-1)*topPlaysPerPage, topPlaysPerPage)
	return ids, err
}

// queryPlays returns the plays with these ids, in the same order, with who played them.
func queryPlays(md common.MethodData, table string, ids []int64) ([]topPlay, error) {
	plays := []topPlay{}
	if len(ids) == 0 {
		return plays, nil
	}
	query, params, err := sqlx.In(fmt.Sprintf(`
		SELECT %[2]s
		FROM %[1]s
		INNER JOIN beatmaps ON beatmaps.beatmap_md5 = %[1]s.beatmap_md5
		WHERE %[1]s.id IN (?)
		ORDER BY FIELD(%[1]s.id, ?)`, table, userScoreColumns(table)), ids, ids)
	if err != nil {
		return nil, err
	}
	rows, err := md.DB.Query(query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var userIDs []int
	for rows.Next() {
		score, err := scanUserScore(rows)
		if err != nil {
			return nil, err
		}
		plays = append(plays, topPlay{userScore: score})
		userIDs = append(userIDs, score.UserID)
	}
	if err := rows.Err(); err != nil || len(plays) == 0 {
		return plays, err
	}

	query, params, err = sqlx.In("SELECT id, username, country, privileges FROM users WHERE id IN (?)", userIDs)
	if err != nil {
		return nil, err
	}
	var users []topPlayUser
	if err := md.DB.Select(&users, query, params...); err != nil {
		return nil, err
	}
	byID := make(map[int]topPlayUser, len(users))
	for _, user := range users {
		byID[user.ID] = user
	}
	for i := range plays {
		plays[i].User = byID[plays[i].UserID]
	}
	return plays, nil
}
