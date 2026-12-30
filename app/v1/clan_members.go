package v1

import (
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/osuAkatsuki/akatsuki-api/common"
	"golang.org/x/sync/errgroup"
	"gopkg.in/redis.v5"
)

// visibleClanMember is the condition for the members of a clan that everybody can see. Restricted players aren't among them.
const visibleClanMember = "users.clan_id = ? AND (users.privileges & 3) = 3"

// maxListedClanMembers bounds what a request can cost. Clans are full with clanMemberLimit, which only joining checks.
const maxListedClanMembers = 100

// clanBoard is one of the leaderboards that a clan's members can be compared on.
type clanBoard struct {
	// statsMode is the one in user_stats, which has a number for each mode of vanilla, relax and autopilot.
	statsMode int
	mode      int
	scores    string
	// ranks is where redis has the players of the leaderboard, by their pp.
	ranks string
}

// clanBoardOf returns the leaderboard for the arguments m and rx, and false if there is none.
func clanBoardOf(m, rx string) (clanBoard, bool) {
	mode, relax := common.Int(m), common.Int(rx)
	tables := [...]struct{ scores, ranks string }{
		{"scores", "ripple:leaderboard:"},
		{"scores_relax", "ripple:relaxboard:"},
		{"scores_ap", "ripple:autoboard:"},
	}
	if mode < 0 || mode >= len(modesToReadable) || relax < 0 || relax >= len(tables) {
		return clanBoard{}, false
	}
	return clanBoard{
		statsMode: mode + relax*4,
		mode:      mode,
		scores:    tables[relax].scores,
		ranks:     tables[relax].ranks + modesToReadable[mode],
	}, true
}

// clanAndBoard returns what a request about a clan's members asks for, or how to refuse it.
func clanAndBoard(md common.MethodData) (clanID int, board clanBoard, refusal common.CodeMessager) {
	clanID = common.Int(md.Query("id"))
	if clanID <= 0 {
		return 0, board, ErrMissingField("id")
	}
	board, ok := clanBoardOf(md.Query("m"), md.Query("rx"))
	if !ok {
		return 0, board, common.SimpleResponse(400, "invalid mode or relax value")
	}
	if _, err := getClan(clanID, md); err == sql.ErrNoRows {
		return 0, board, errClanNotFound
	} else if err != nil {
		md.Err(err)
		return 0, board, Err500
	}
	return clanID, board, nil
}

type clanMemberStats struct {
	ID         int                `json:"id"`
	Username   string             `json:"username"`
	Country    string             `json:"country"`
	AvatarURLs common.AvatarURLs  `json:"avatar_urls"`
	ChosenMode clanMemberModeData `json:"chosen_mode"`
}

type clanMemberModeData struct {
	PP       int     `json:"pp"`
	Accuracy float64 `json:"accuracy"`
	// Null for those who aren't on the leaderboard, such as inactive players.
	GlobalLeaderboardRank *int `json:"global_leaderboard_rank"`
}

// ClanMembersStatsGET retrieves a clan's members with their statistics in a mode, those with the most pp first.
func ClanMembersStatsGET(md common.MethodData) common.CodeMessager {
	clanID, board, refusal := clanAndBoard(md)
	if refusal != nil {
		return refusal
	}
	members, err := queryClanMemberStats(md, clanID, board)
	if err == nil {
		err = fillClanMemberRanks(md.R, board, members)
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	return struct {
		common.ResponseBase
		Members []clanMemberStats `json:"members"`
	}{common.ResponseBase{Code: 200}, members}
}

func queryClanMemberStats(md common.MethodData, clanID int, board clanBoard) ([]clanMemberStats, error) {
	rows, err := md.DB.Query(`
		SELECT users.id, users.username, users.country, users.avatar_upload_id,
			COALESCE(user_stats.pp, 0), COALESCE(user_stats.avg_accuracy, 0)
		FROM users
		LEFT JOIN user_stats ON user_stats.user_id = users.id AND user_stats.mode = ?
		WHERE `+visibleClanMember+`
		ORDER BY COALESCE(user_stats.pp, 0) DESC, users.id
		LIMIT ?`, board.statsMode, clanID, maxListedClanMembers)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := []clanMemberStats{}
	for rows.Next() {
		var m clanMemberStats
		if err := rows.Scan(&m.ID, &m.Username, &m.Country, &m.AvatarURLs, &m.ChosenMode.PP, &m.ChosenMode.Accuracy); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

// fillClanMemberRanks looks up all ranks at once.
func fillClanMemberRanks(r *redis.Client, board clanBoard, members []clanMemberStats) error {
	if len(members) == 0 {
		return nil
	}
	ranks := make([]*redis.IntCmd, len(members))
	// It returns the first error of any command, which redis.Nil is too. So each is looked at below.
	r.Pipelined(func(pipe *redis.Pipeline) error {
		for i, member := range members {
			ranks[i] = pipe.ZRevRank(board.ranks, strconv.Itoa(member.ID))
		}
		return nil
	})
	for i, rank := range ranks {
		index, err := rank.Result()
		if err == redis.Nil {
			continue
		}
		if err != nil {
			return err
		}
		position := int(index) + 1
		members[i].ChosenMode.GlobalLeaderboardRank = &position
	}
	return nil
}

type clanScoreUser struct {
	ID         int               `json:"id"`
	Username   string            `json:"username"`
	AvatarURLs common.AvatarURLs `json:"avatar_urls"`
}

type clanScore struct {
	userScore
	User clanScoreUser `json:"user"`
}

// ClanScoresBestGET retrieves the best score of each of a clan's members on ranked and approved beatmaps, by pp, those
// with the most pp first.
func ClanScoresBestGET(md common.MethodData) common.CodeMessager {
	clanID, board, refusal := clanAndBoard(md)
	if refusal != nil {
		return refusal
	}
	scores, err := queryClanBestScores(md, clanID, board)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return struct {
		common.ResponseBase
		Scores []clanScore `json:"scores"`
	}{common.ResponseBase{Code: 200}, scores}
}

func queryClanBestScores(md common.MethodData, clanID int, board clanBoard) ([]clanScore, error) {
	members, err := queryClanScoreUsers(md, clanID)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return []clanScore{}, nil
	}
	ids, err := queryBestScoreIDs(md.DB, board, slices.Sorted(maps.Keys(members)))
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []clanScore{}, nil
	}
	query, params, err := sqlx.In(fmt.Sprintf(`
		SELECT %[2]s
		FROM %[1]s
		INNER JOIN beatmaps ON beatmaps.beatmap_md5 = %[1]s.beatmap_md5
		WHERE %[1]s.id IN (?)
		ORDER BY %[1]s.pp DESC, %[1]s.id DESC %[3]s`,
		board.scores, userScoreColumns(board.scores),
		common.Paginate(md.Query("p"), md.Query("l"), maxListedClanMembers)), ids)
	if err != nil {
		return nil, err
	}
	rows, err := md.DB.Query(query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	scores := []clanScore{}
	for rows.Next() {
		score, err := scanUserScore(rows)
		if err != nil {
			return nil, err
		}
		scores = append(scores, clanScore{score, members[score.UserID]})
	}
	return scores, rows.Err()
}

// queryBestScoreIDs returns the best score of each player who has one. Most of
// these aren't in memory, and a query waits for one read from the disk after the
// other. So the players are split between a few queries that run at once.
func queryBestScoreIDs(db *sqlx.DB, board clanBoard, players []int) ([]int64, error) {
	const mostQueries = 4
	found := make([][]int64, mostQueries)
	var queries errgroup.Group
	playersPerQuery := (len(players) + mostQueries - 1) / mostQueries
	for i, some := range slices.Collect(slices.Chunk(players, max(playersPerQuery, 1))) {
		queries.Go(func() error {
			// One SELECT for each player, so that MySQL reads their (userid, play_mode, completed, pp) index from the
			// end and stops at the first score. In a LATERAL join, it would sort all of their scores. What's best is
			// the same as in UserScoresBestGET.
			best := make([]string, 0, len(some))
			params := make([]interface{}, 0, 2*len(some))
			for _, id := range some {
				best = append(best, fmt.Sprintf(`(
					SELECT %[1]s.id FROM %[1]s
					INNER JOIN beatmaps ON beatmaps.beatmap_md5 = %[1]s.beatmap_md5
					WHERE %[1]s.userid = ? AND %[1]s.play_mode = ? AND %[1]s.completed = 3
					AND beatmaps.ranked IN (2, 3)
					ORDER BY %[1]s.pp DESC, %[1]s.id DESC
					LIMIT 1)`, board.scores))
				params = append(params, id, board.mode)
			}
			return db.Select(&found[i], strings.Join(best, " UNION ALL "), params...)
		})
	}
	if err := queries.Wait(); err != nil {
		return nil, err
	}
	return slices.Concat(found...), nil
}

// queryClanScoreUsers returns a clan's members by their ID.
func queryClanScoreUsers(md common.MethodData, clanID int) (map[int]clanScoreUser, error) {
	rows, err := md.DB.Query("SELECT users.id, users.username, users.avatar_upload_id FROM users WHERE "+visibleClanMember+" ORDER BY users.id LIMIT ?",
		clanID, maxListedClanMembers)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := map[int]clanScoreUser{}
	for rows.Next() {
		var member clanScoreUser
		if err := rows.Scan(&member.ID, &member.Username, &member.AvatarURLs); err != nil {
			return nil, err
		}
		members[member.ID] = member
	}
	return members, rows.Err()
}
