package v1

import (
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	redis "gopkg.in/redis.v5"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"zxq.co/ripple/ocl"
)

// leaderboardUserDB is used for scanning from database
type leaderboardUserDB struct {
	userDataDB
	PlayStyle     int `db:"play_style"`
	FavouriteMode int `db:"favourite_mode"`
}

// leaderboardUser is used for API responses
type leaderboardUser struct {
	userData
	ChosenMode    modeData `json:"chosen_mode"`
	PlayStyle     int      `json:"play_style"`
	FavouriteMode int      `json:"favourite_mode"`
	// Rank30DaysAgo is what the place in this leaderboard was, which is the one
	// of a country if that was asked for. It's null for who had none, and by
	// score, whose ranks aren't recorded.
	Rank30DaysAgo *int `json:"rank_30_days_ago"`
}

// toLeaderboardUser converts leaderboardUserDB to leaderboardUser
func (lub *leaderboardUserDB) toLeaderboardUser(eligibleTitles []eligibleTitle) leaderboardUser {
	return leaderboardUser{
		userData:      lub.userDataDB.toUserData(eligibleTitles),
		PlayStyle:     lub.PlayStyle,
		FavouriteMode: lub.FavouriteMode,
	}
}

type leaderboardResponse struct {
	common.ResponseBase
	Users []leaderboardUser `json:"users"`
}

const lbUserQuery = `
		SELECT
			users.id, users.username, users.register_datetime, users.privileges, users.latest_activity,
			users.username_aka, users.country, users.user_title, users.play_style, users.favourite_mode,

			user_stats.ranked_score, user_stats.total_score, user_stats.playcount,
			user_stats.replays_watched, user_stats.total_hits,
			user_stats.avg_accuracy, user_stats.pp
		FROM users
		INNER JOIN user_stats ON user_stats.user_id = users.id `

// leaderboardByScore returns a page of the players with the most ranked score, of one country or of all.
func leaderboardByScore(page int, length int, rx int, modeInt int, country string, md common.MethodData) []leaderboardUser {
	var rows *sql.Rows
	var err error
	if country == "" {
		rows, err = md.DB.Query(`
			SELECT
				users.id, users.username, users.register_datetime, users.privileges, users.latest_activity,
				users.username_aka, users.country, users.user_title, users.play_style, users.favourite_mode,

				user_stats.ranked_score, user_stats.total_score, user_stats.playcount,
				user_stats.replays_watched, user_stats.total_hits,
				user_stats.avg_accuracy, user_stats.pp
			FROM users
			INNER JOIN user_stats ON user_stats.user_id = users.id
			WHERE (users.privileges & 3) >= 3 AND user_stats.mode = ?
			ORDER BY user_stats.ranked_score DESC, user_stats.pp DESC
			LIMIT ?, ?`, modeInt+(rx*4), page*length, length)
	} else {
		rows, err = md.DB.Query(`
			SELECT
				users.id, users.username, users.register_datetime, users.privileges, users.latest_activity,
				users.username_aka, users.country, users.user_title, users.play_style, users.favourite_mode,

				user_stats.ranked_score, user_stats.total_score, user_stats.playcount,
				user_stats.replays_watched, user_stats.total_hits,
				user_stats.avg_accuracy, user_stats.pp
			FROM users
			INNER JOIN user_stats ON user_stats.user_id = users.id
			WHERE (users.privileges & 3) >= 3 AND user_stats.mode = ? AND users.country = ?
			ORDER BY user_stats.ranked_score DESC, user_stats.pp DESC
			LIMIT ?, ?`, modeInt+(rx*4), country, page*length, length)
	}
	if err != nil {
		md.Err(err)
		return make([]leaderboardUser, 0)
	}
	defer rows.Close()
	var users []leaderboardUser
	for i := 1; rows.Next(); i++ {
		userDB := leaderboardUserDB{}
		var chosenMode modeData

		err := rows.Scan(
			&userDB.ID, &userDB.Username, &userDB.RegisteredOn, &userDB.Privileges, &userDB.LatestActivity,

			&userDB.UsernameAKA, &userDB.Country, &userDB.UserTitle, &userDB.PlayStyle, &userDB.FavouriteMode,

			&chosenMode.RankedScore, &chosenMode.TotalScore, &chosenMode.PlayCount,
			&chosenMode.ReplaysWatched, &chosenMode.TotalHits,
			&chosenMode.Accuracy, &chosenMode.PP,
		)
		if err != nil {
			md.Err(err)
			continue
		}

		chosenMode.Level = ocl.GetLevelPrecise(int64(chosenMode.TotalScore))

		var eligibleTitles []eligibleTitle
		eligibleTitles, err = getEligibleTitles(md, userDB.ID, userDB.Privileges)
		if err != nil {
			md.Err(err)
			return make([]leaderboardUser, 0)
		}

		// Convert to API response format
		u := userDB.toLeaderboardUser(eligibleTitles)
		u.ChosenMode = chosenMode

		users = append(users, u)
	}
	return users
}

// LeaderboardGET gets the leaderboard.
func LeaderboardGET(md common.MethodData) common.CodeMessager {
	m := getMode(md.Query("mode"))
	modeInt := getModeInt(m)

	// md.Query.Country
	p := common.Int(md.Query("p")) - 1
	if p < 0 {
		p = 0
	}
	l := common.InString(1, md.Query("l"), 500, 50)
	rx := common.Int(md.Query("rx"))
	if md.Query("sort") == "score" {
		resp := leaderboardResponse{ResponseBase: common.ResponseBase{Code: 200}}
		if isASCII(md.Query("country")) { // MySQL can't compare the column with anything else.
			resp.Users = leaderboardByScore(p, l, rx, modeInt, md.Query("country"), md)
		}
		return resp
	}
	key := "ripple:leaderboard:" + m
	if rx == 1 {
		key = "ripple:relaxboard:" + m
	} else if rx == 2 {
		key = "ripple:autoboard:" + m
	}
	if md.Query("country") != "" {
		key += ":" + strings.ToLower(md.Query("country"))
	}

	results, err := md.R.ZRevRange(key, int64(p*l), int64(p*l+l-1)).Result()
	if err != nil {
		md.Err(err)
		return Err500
	}

	var resp leaderboardResponse
	resp.Code = 200
	if len(results) == 0 {
		return resp
	}

	// In the order of redis, so that who has as much pp as others is where their rank says.
	var query = lbUserQuery + `WHERE users.id IN (?) AND (users.privileges & 3) = 3 AND user_stats.mode = ? ORDER BY FIELD(users.id, ?)`
	query, params, _ := sqlx.In(query, results, modeInt+(rx*4), results)
	rows, err := md.DB.Query(query, params...)
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	for rows.Next() {
		userDB := leaderboardUserDB{}
		var chosenMode modeData

		err := rows.Scan(
			&userDB.ID, &userDB.Username, &userDB.RegisteredOn, &userDB.Privileges, &userDB.LatestActivity,

			&userDB.UsernameAKA, &userDB.Country, &userDB.UserTitle, &userDB.PlayStyle, &userDB.FavouriteMode,

			&chosenMode.RankedScore, &chosenMode.TotalScore, &chosenMode.PlayCount,
			&chosenMode.ReplaysWatched, &chosenMode.TotalHits,
			&chosenMode.Accuracy, &chosenMode.PP,
		)
		if err != nil {
			md.Err(err)
			continue
		}

		chosenMode.Level = ocl.GetLevelPrecise(int64(chosenMode.TotalScore))

		var eligibleTitles []eligibleTitle
		eligibleTitles, err = getEligibleTitles(md, userDB.ID, userDB.Privileges)
		if err != nil {
			md.Err(err)
			return Err500
		}

		// Convert to API response format
		u := userDB.toLeaderboardUser(eligibleTitles)
		u.ChosenMode = chosenMode
		if rx == 1 {
			if i := relaxboardPosition(md.R, m, u.ID); i != nil {
				u.ChosenMode.GlobalLeaderboardRank = i
			}
			if i := rxcountryPosition(md.R, m, u.ID, u.Country); i != nil {
				u.ChosenMode.CountryLeaderboardRank = i
			}
		} else if rx == 2 {
			if i := autoboardPosition(md.R, m, u.ID); i != nil {
				u.ChosenMode.GlobalLeaderboardRank = i
			}
			if i := apcountryPosition(md.R, m, u.ID, u.Country); i != nil {
				u.ChosenMode.CountryLeaderboardRank = i
			}
		} else {
			if i := leaderboardPosition(md.R, m, u.ID); i != nil {
				u.ChosenMode.GlobalLeaderboardRank = i
			}
			if i := countryPosition(md.R, m, u.ID, u.Country); i != nil {
				u.ChosenMode.CountryLeaderboardRank = i
			}
		}
		resp.Users = append(resp.Users, u)
	}
	// The leaderboard is worth showing without them.
	err = fillRanks30DaysAgo(md, resp.Users, modeInt+(rx*4), md.Query("country") != "", time.Now())
	if err != nil {
		md.Err(err)
	}
	return resp
}

// fillRanks30DaysAgo adds the ranks that were recorded in the night 30 days ago.
func fillRanks30DaysAgo(md common.MethodData, users []leaderboardUser, statsMode int, inCountry bool, now time.Time) error {
	if len(users) == 0 {
		return nil
	}
	ids := make([]int, len(users))
	for i, user := range users {
		ids[i] = user.ID
	}
	// rank is a reserved word in MySQL 8.
	column := "`rank`"
	if inCountry {
		column = "country_rank"
	}
	// Everybody's are recorded once a night. The second day is for a night that was skipped or late.
	until := now.UTC().AddDate(0, 0, -30)
	query, args, err := sqlx.In("SELECT user_id, COALESCE("+column+", 0) AS place "+
		"FROM user_profile_history WHERE user_id IN (?) AND mode = ? "+
		"AND captured_at > ? AND captured_at <= ? ORDER BY captured_at",
		ids, statsMode, until.AddDate(0, 0, -2), until)
	if err != nil {
		return err
	}
	var captures []rankCapture
	if err := md.DB.Select(&captures, md.DB.Rebind(query), args...); err != nil {
		return err
	}
	places := latestRanks(captures)
	for i := range users {
		if place, ok := places[users[i].ID]; ok {
			users[i].Rank30DaysAgo = &place
		}
	}
	return nil
}

// rankCapture is a recorded rank, which is 0 for who had none.
type rankCapture struct {
	UserID int `db:"user_id"`
	Place  int `db:"place"`
}

// latestRanks returns the last rank of each user in captures, which are sorted
// by time. It leaves out those whose last capture has no rank.
func latestRanks(captures []rankCapture) map[int]int {
	ranks := make(map[int]int, len(captures))
	for _, capture := range captures {
		if capture.Place == 0 {
			delete(ranks, capture.UserID)
		} else {
			ranks[capture.UserID] = capture.Place
		}
	}
	return ranks
}

func leaderboardPosition(r *redis.Client, mode string, user int) *int {
	return _position(r, "ripple:leaderboard:"+mode, user)
}

func countryPosition(r *redis.Client, mode string, user int, country string) *int {
	return _position(r, "ripple:leaderboard:"+mode+":"+strings.ToLower(country), user)
}

func relaxboardPosition(r *redis.Client, mode string, user int) *int {
	return _position(r, "ripple:relaxboard:"+mode, user)
}

func rxcountryPosition(r *redis.Client, mode string, user int, country string) *int {
	return _position(r, "ripple:relaxboard:"+mode+":"+strings.ToLower(country), user)
}

func autoboardPosition(r *redis.Client, mode string, user int) *int {
	return _position(r, "ripple:autoboard:"+mode, user)
}

func apcountryPosition(r *redis.Client, mode string, user int, country string) *int {
	return _position(r, "ripple:autoboard:"+mode+":"+strings.ToLower(country), user)
}

func _position(r *redis.Client, key string, user int) *int {
	res := r.ZRevRank(key, strconv.Itoa(user))
	if res.Err() == redis.Nil {
		return nil
	}
	x := int(res.Val()) + 1
	return &x
}
