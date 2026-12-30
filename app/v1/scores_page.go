package v1

import (
	"fmt"
	"strconv"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

const maxScoresPerPage = 100

// scoresPage says which of a player's scores to return: the first ones, or
// those that follow the last score of the page before. MySQL finds that score in
// an index, while it would have to read every score that a page number skips.
type scoresPage struct {
	after int64 // The ID of the last score of the page before. 0 for the first page.
	limit string
}

func requestedScoresPage(md common.MethodData) (scoresPage, common.CodeMessager) {
	if common.Int(md.Query("p")) > 1 {
		return scoresPage{}, common.SimpleResponse(400,
			"p can't go past the first page. For the next page, pass the id of the last score you got as after.")
	}
	page := scoresPage{limit: common.Paginate("1", md.Query("l"), maxScoresPerPage)}
	if md.Query("after") == "" {
		return page, nil
	}
	after, err := strconv.ParseInt(md.Query("after"), 10, 64)
	if err != nil || after < 1 {
		return scoresPage{}, common.SimpleResponse(400, "after must be the id of a score")
	}
	page.after = after
	return page, nil
}

func scoresTable(rx int) string {
	switch rx {
	case 1:
		return "scores_relax"
	case 2:
		return "scores_ap"
	default:
		return "scores"
	}
}

// followingByID is for lists in the order of `idColumn`, newest first.
func (page scoresPage) followingByID(idColumn string) string {
	if page.after == 0 {
		return ""
	}
	return fmt.Sprintf("AND %s < %d", idColumn, page.after)
}

// followingByPP is for lists by pp, where ties go to the newer score. MySQL looks
// the pp up, because it rounds the floats that it returns. Callers replace
// "scores" with the table, as in the rest of their query.
func (page scoresPage) followingByPP() string {
	if page.after == 0 {
		return ""
	}
	pp := fmt.Sprintf("(SELECT previous.pp FROM scores previous WHERE previous.id = %d)", page.after)
	return fmt.Sprintf("AND scores.pp <= %[1]s AND (scores.pp < %[1]s OR scores.id < %[2]d)", pp, page.after)
}

// refuseUnknownScore refuses to continue after a score that this player doesn't
// have in this mode. It has no pp to continue from, which would look like the
// end of the list. All scores of players that aren't public are unknown.
func (page scoresPage) refuseUnknownScore(md common.MethodData, rx int, whereUser string, user interface{}, mode int) common.CodeMessager {
	if page.after == 0 {
		return nil
	}
	table := scoresTable(rx)
	var known bool
	err := md.DB.QueryRow(fmt.Sprintf(`SELECT EXISTS (
		SELECT 1 FROM %[1]s
		INNER JOIN users ON users.id = %[1]s.userid
		WHERE %[1]s.id = ? AND %[2]s AND %[3]s AND %[1]s.play_mode = ?)`,
		table, whereUser, md.User.OnlyUserPublic(true)),
		page.after, user, mode).Scan(&known)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if !known {
		return common.SimpleResponse(400, "after must be the id of a score of this player in this mode")
	}
	return nil
}
