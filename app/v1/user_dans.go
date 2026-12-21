package v1

import (
	"database/sql"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

type userDan struct {
	Ladder string `json:"ladder"`
	// Level counts from the easiest dan of the ladder, which is 1.
	Level int    `json:"level"`
	Name  string `json:"name"`
	// Symbol is what a dan beyond the numbered ones is known by, such as a Greek letter.
	Symbol *string `json:"symbol"`
	// Granted says whether staff gave it to the player, who proved it elsewhere.
	Granted bool `json:"granted"`
}

type userDansResponse struct {
	common.ResponseBase
	Dans []userDan `json:"dans"`
}

// UserDansGET returns the highest dan that a player has in each ladder. Ladders
// that they don't have one in are left out.
func UserDansGET(md common.MethodData) common.CodeMessager {
	shouldRet, whereClause, param := whereClauseUser(md, "users")
	if shouldRet != nil {
		return *shouldRet
	}

	var userID int
	err := md.DB.Get(&userID,
		"SELECT users.id FROM users WHERE "+whereClause+" AND "+md.User.OnlyUserPublic(true), param)
	switch {
	case err == sql.ErrNoRows:
		return common.SimpleResponse(404, "That user could not be found!")
	case err != nil:
		md.Err(err)
		return Err500
	}

	resp := userDansResponse{Dans: []userDan{}}
	// A clear counts for as long as its score exists. A dan that was both earned
	// and granted is shown as earned.
	err = md.DB.Select(&resp.Dans, `
		SELECT ladder, level, name, symbol, granted
		FROM (
			SELECT dans.ladder, dans.level, dans.name, dans.symbol, owned.granted,
				ROW_NUMBER() OVER (
					PARTITION BY dans.ladder
					ORDER BY dans.level DESC, owned.granted
				) AS place
			FROM (
				SELECT dan_clears.dan_id, FALSE AS granted
				FROM dan_clears
				INNER JOIN scores ON scores.id = dan_clears.score_id
				WHERE dan_clears.user_id = ?
				UNION ALL
				SELECT dan_grants.dan_id, TRUE AS granted
				FROM dan_grants
				WHERE dan_grants.user_id = ?
			) AS owned
			INNER JOIN dans ON dans.id = owned.dan_id
		) AS ranked
		WHERE place = 1
		ORDER BY ladder`, userID, userID)
	if err != nil {
		md.Err(err)
		return Err500
	}
	resp.Code = 200
	return resp
}
