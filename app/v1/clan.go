package v1

import (
	"database/sql"

	"regexp"
	"strconv"
	"strings"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"zxq.co/x/rs"
)

type Clan struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Tag         string `json:"tag"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Owner       int    `json:"owner"`
	Status      int    `json:"status"`
}

var errClanNotFound = common.Refuse(404, "clan_not_found", "clan not found")

// errClanChanged is for what was true when the player opened the page of their clan, but isn't anymore.
var errClanChanged = common.Refuse(409, "clan_changed", "The clan has changed since you opened its page, so nothing was done.")

const (
	ClanClosed = iota
	ClanOpen
	ClanInviteOnly
	ClanRequestsOpen
)

const clanMemberLimit = 25

var clanNameRegex = regexp.MustCompile(`^[A-Za-z0-9 '_\[\]-]{2,15}$`)

type SingleClanResponse struct {
	common.ResponseBase
	Clan `json:"clan"`
}

// clansGET retrieves all the clans on this ripple instance.
func ClansGET(md common.MethodData) common.CodeMessager {
	if md.Query("id") != "" {
		r := SingleClanResponse{}
		var err error
		r.Clan, err = getClan(common.Int(md.Query("id")), md)
		if err == sql.ErrNoRows {
			return errClanNotFound
		}
		if err != nil {
			md.Err(err)
			return Err500
		}
		r.ResponseBase.Code = 200
		return r
	}
	type Res struct {
		common.ResponseBase
		Clans []Clan `json:"clans"`
	}
	r := Res{}
	rows, err := md.DB.Query("SELECT id, name, description, tag, icon, owner, status FROM clans " + common.Paginate(md.Query("p"), md.Query("l"), 50))
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	for rows.Next() {
		var c Clan
		err = rows.Scan(&c.ID, &c.Name, &c.Description, &c.Tag, &c.Icon, &c.Owner, &c.Status)
		if err != nil {
			md.Err(err)
			return Err500
		}
		r.Clans = append(r.Clans, c)
	}
	r.ResponseBase.Code = 200
	return r
}

func ClanLeaderboardGET(md common.MethodData) common.CodeMessager {
	mode := common.Int(md.Query("m"))
	page, err := strconv.Atoi(md.Query("p"))
	if err != nil || page == 0 {
		page = 1
	}
	type clanLbData struct {
		ID         int      `json:"id"`
		Name       string   `json:"name"`
		Tag        string   `json:"tag"`
		ChosenMode modeData `json:"chosen_mode"`
	}
	type clanLeaderboard struct {
		Page  int          `json:"page"`
		Clans []clanLbData `json:"clans"`
	}
	relax := common.Int(md.Query("rx"))
	if relax < 0 || relax > 2 {
		return common.SimpleResponse(400, "invalid relax value")
	}

	cl := clanLeaderboard{Page: page}
	q := `SELECT SUM(pp) / (COUNT(clan_id) + 1) AS pp, SUM(ranked_score),
	    SUM(total_score), SUM(playcount),
		AVG(avg_accuracy), clans.name, clans.id, clans.tag
		FROM user_stats
		INNER JOIN users ON users.id = user_stats.user_id
		INNER JOIN clans ON clans.id = users.clan_id
		WHERE users.clan_id <> 0
		AND user_stats.mode = ?
		AND users.privileges & 1
		GROUP BY users.clan_id
		ORDER BY pp DESC
		LIMIT ?, 50`

	rows, err := md.DB.Query(q, mode+(relax*4), (page-1)*50)
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	for i := 1; rows.Next(); i++ {
		clan := clanLbData{}
		var pp float64
		err = rows.Scan(&pp, &clan.ChosenMode.RankedScore, &clan.ChosenMode.TotalScore, &clan.ChosenMode.PlayCount, &clan.ChosenMode.Accuracy, &clan.Name, &clan.ID, &clan.Tag)
		if err != nil {
			md.Err(err)
			return Err500
		}
		clan.ChosenMode.PP = int(pp)
		rank := i + (page-1)*50
		clan.ChosenMode.GlobalLeaderboardRank = &rank
		cl.Clans = append(cl.Clans, clan)
	}
	type Res struct {
		common.ResponseBase
		clanLeaderboard
	}
	r := Res{clanLeaderboard: cl}
	r.ResponseBase.Code = 200
	return r
}

func ClanStatsGET(md common.MethodData) common.CodeMessager {
	if md.Query("id") == "" {
		return ErrMissingField("id")
	}
	id, err := strconv.Atoi(md.Query("id"))
	if err != nil {
		return common.SimpleResponse(400, "please pass a valid ID")
	}
	mode := common.Int(md.Query("m"))

	type clanModeStats struct {
		Clan
		ChosenMode modeData `json:"chosen_mode"`
	}

	relax := common.Int(md.Query("rx"))
	if relax < 0 || relax > 2 {
		return common.SimpleResponse(400, "invalid relax value")
	}

	type Res struct {
		common.ResponseBase
		Clan clanModeStats `json:"clan"`
	}
	cms := clanModeStats{}
	cms.Clan, err = getClan(id, md)
	if err == sql.ErrNoRows {
		return errClanNotFound
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	// Sums of nothing are NULL, which is the case if all members are restricted.
	q := `SELECT COALESCE(SUM(pp) / (COUNT(users.clan_id) + 1), 0) AS pp, COALESCE(SUM(ranked_score), 0),
		COALESCE(SUM(total_score), 0), COALESCE(SUM(playcount), 0), COALESCE(SUM(replays_watched), 0),
		COALESCE(AVG(avg_accuracy), 0), COALESCE(SUM(total_hits), 0)
		FROM user_stats INNER JOIN users ON users.id = user_stats.user_id
		WHERE users.clan_id = ? AND user_stats.mode = ? AND users.privileges & 1`
	var pp float64
	err = md.DB.QueryRow(q, id, mode+(relax*4)).Scan(
		&pp, &cms.ChosenMode.RankedScore,
		&cms.ChosenMode.TotalScore, &cms.ChosenMode.PlayCount, &cms.ChosenMode.ReplaysWatched,
		&cms.ChosenMode.Accuracy, &cms.ChosenMode.TotalHits,
	)
	if err != nil {
		md.Err(err)
		return Err500
	}

	cms.ChosenMode.PP = int(pp)
	var rank int
	err = md.DB.QueryRow(`
		SELECT COUNT(pp)
		FROM (
			SELECT SUM(pp) / (COUNT(clan_id) + 1) AS pp
			FROM user_stats INNER JOIN users ON users.id = user_stats.user_id
			WHERE clan_id <> 0
			AND user_stats.mode = ?
			AND (users.privileges & 3) >= 3
			GROUP BY clan_id
		) x
		WHERE x.pp >= ?`,
		mode+(relax*4),
		cms.ChosenMode.PP,
	).Scan(&rank)
	if err != nil {
		md.Err(err)
		return Err500
	}
	cms.ChosenMode.GlobalLeaderboardRank = &rank
	r := Res{Clan: cms}
	r.ResponseBase.Code = 200
	return r
}

func ResolveInviteGET(md common.MethodData) common.CodeMessager {
	s := md.Query("invite")
	if s == "" {
		return ErrMissingField("invite")
	}
	type Res struct {
		common.ResponseBase
		Clan Clan `json:"clan"`
	}

	clan := Clan{}
	err := md.DB.QueryRow("SELECT id, name, description, tag, icon, owner FROM clans WHERE invite = ?", s).Scan(&clan.ID, &clan.Name, &clan.Description, &clan.Tag, &clan.Icon, &clan.Owner)
	if err != nil {
		if err == sql.ErrNoRows {
			return common.SimpleResponse(404, "No clan with given invite found.")
		} else {
			md.Err(err)
			return Err500
		}
	}
	r := Res{Clan: clan}
	r.ResponseBase.Code = 200
	return r
}

func ClanJoinPOST(md common.MethodData) common.CodeMessager {
	if md.ID() == 0 {
		return common.SimpleResponse(401, "not authorised")
	}

	var u struct {
		ID     int    `json:"id,omitempty"`
		Invite string `json:"invite,omitempty"`
	}
	md.Unmarshal(&u)
	u.Invite = strings.TrimSpace(u.Invite)
	if u.ID <= 0 && u.Invite == "" {
		return common.SimpleResponse(400, "id or invite required")
	}

	// The player and the clan stay locked until the end, so that what was checked is still true when it's saved.
	var clan Clan
	var answer common.CodeMessager
	err := inTransaction(md, func(tx *sql.Tx) error {
		current, err := lockClanOf(tx, md.ID())
		if err != nil {
			return err
		}
		if current != 0 {
			answer = common.Refuse(403, "already_in_a_clan", "already joined a clan")
			return nil
		}

		if u.Invite != "" {
			err = tx.QueryRow("SELECT id, name, description, tag, icon, owner, status FROM clans WHERE invite = ? FOR UPDATE", u.Invite).
				Scan(&clan.ID, &clan.Name, &clan.Description, &clan.Tag, &clan.Icon, &clan.Owner, &clan.Status)
		} else {
			err = tx.QueryRow("SELECT id, name, description, tag, icon, owner, status FROM clans WHERE id = ? FOR UPDATE", u.ID).
				Scan(&clan.ID, &clan.Name, &clan.Description, &clan.Tag, &clan.Icon, &clan.Owner, &clan.Status)
		}
		if err == sql.ErrNoRows && u.Invite != "" {
			answer = common.Refuse(404, "invite_not_found", "invalid invite provided")
			return nil
		}
		if err == sql.ErrNoRows {
			answer = errClanNotFound
			return nil
		}
		if err != nil {
			return err
		}
		if clan.Status == ClanClosed || (clan.Status == ClanInviteOnly && u.Invite == "") {
			answer = common.Refuse(403, "closed", "closed")
			return nil
		}

		var members int
		if err := tx.QueryRow("SELECT COUNT(id) FROM users WHERE clan_id = ?", clan.ID).Scan(&members); err != nil {
			return err
		}
		if members >= clanMemberLimit {
			answer = common.Refuse(403, "full", "clan is full")
			return nil
		}

		if clan.Status == ClanRequestsOpen {
			answer = common.SimpleResponse(200, "join request sent")
			_, err = tx.Exec("INSERT INTO clan_requests VALUES (?, ?, DEFAULT) ON DUPLICATE KEY UPDATE time = NOW()", clan.ID, md.ID())
			return err
		}
		_, err = tx.Exec("UPDATE users SET clan_id = ? WHERE id = ?", clan.ID, md.ID())
		return err
	})
	if err != nil {
		md.Err(err)
		return Err500
	}
	if answer != nil {
		return answer
	}

	announceClanChange(md, md.ID())

	return SingleClanResponse{common.ResponseBase{Code: 200}, clan}
}

// announceClanChange tells the game server that players joined or left a clan, so that it opens or closes their clan chat.
func announceClanChange(md common.MethodData, userIDs ...int) {
	for _, userID := range userIDs {
		md.R.Publish("api:update_user_clan", strconv.Itoa(userID))
	}
}

// lockClanOf returns the clan that a player is in, or 0. It can't change until the end of the transaction.
func lockClanOf(tx *sql.Tx, userID int) (clanID int, err error) {
	err = tx.QueryRow("SELECT clan_id FROM users WHERE id = ? FOR UPDATE", userID).Scan(&clanID)
	return clanID, err
}

// ClanLeavePOST takes the player out of their clan. If it's theirs, all others leave it too, and it's deleted.
//
// The clan can have another owner since the player opened its page. So they say which clan they mean, and whether they want
// to disband it, and nothing happens if that isn't possible anymore. hanayo says neither.
func ClanLeavePOST(md common.MethodData) common.CodeMessager {
	if md.ID() == 0 {
		return common.SimpleResponse(401, "not authorised")
	}
	var request struct {
		ClanID  *int  `json:"clan_id"`
		Disband *bool `json:"disband"`
	}
	if len(md.Ctx.PostBody()) > 0 && md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}

	message := "success"
	left := []int{md.ID()}
	var refusal common.CodeMessager
	err := inTransaction(md, func(tx *sql.Tx) error {
		clanID, err := lockClanOf(tx, md.ID())
		if err != nil {
			return err
		}
		if clanID == 0 {
			refusal = common.SimpleResponse(403, "You haven't joined any clan...")
			return nil
		}
		if request.ClanID != nil && *request.ClanID != clanID {
			refusal = errClanChanged
			return nil
		}

		var owner int
		err = tx.QueryRow("SELECT owner FROM clans WHERE id = ? FOR UPDATE", clanID).Scan(&owner)
		// Players can still be in a clan that doesn't exist anymore.
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if request.Disband != nil && *request.Disband != (owner == md.ID()) {
			refusal = errClanChanged
			return nil
		}
		if owner != md.ID() {
			_, err = tx.Exec("UPDATE users SET clan_id = 0 WHERE id = ?", md.ID())
			return err
		}

		message = "disbanded"
		if left, err = lockClanMembers(tx, clanID); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE users SET clan_id = 0 WHERE clan_id = ?", clanID); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM clans WHERE id = ?", clanID)
		return err
	})
	if err != nil {
		md.Err(err)
		return Err500
	}
	if refusal != nil {
		return refusal
	}

	announceClanChange(md, left...)

	return common.SimpleResponse(200, message)
}

// lockClanMembers returns all players in a clan. They can't leave it until the end of the transaction.
func lockClanMembers(tx *sql.Tx, clanID int) ([]int, error) {
	rows, err := tx.Query("SELECT id FROM users WHERE clan_id = ? FOR UPDATE", clanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var members []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		members = append(members, id)
	}
	return members, rows.Err()
}

func ClanSettingsPOST(md common.MethodData) common.CodeMessager {
	if md.ID() == 0 {
		return common.SimpleResponse(401, "not authorised")
	}

	var c Clan
	err := md.DB.QueryRow("SELECT id, tag, description, icon FROM clans WHERE owner = ?", md.ID()).Scan(&c.ID, &c.Tag, &c.Description, &c.Icon)
	if err != nil {
		if err == sql.ErrNoRows {
			return common.SimpleResponse(401, "not authorised")
		}
		md.Err(err)
		return Err500
	}

	u := struct {
		Tag         string `json:"tag,omitempty"`
		Name        string `json:"name,omitempty"`
		Description string `json:"desc,omitempty"`
		// Icon        string `json:"icon,omitempty"`
		Background string `json:"bg,omitempty"`
		Status     int    `json:"status"`
	}{}

	md.Unmarshal(&u)
	u.Tag = strings.TrimSpace(u.Tag)
	u.Name = strings.TrimSpace(u.Name)
	u.Description = common.WithoutOldDomain(u.Description)
	u.Background = common.WithoutOldDomain(u.Background)

	// TODO: this should probably be an uploaded image to be safer..
	/* if u.Icon != "" {
		match, _ := regexp.MatchString(`^https?://(?:www\.)?.+\..+/.+\.(?:jpeg|jpg|png)/?$`, u.Icon)
		if !match {
			return common.SimpleResponse(200, "invalid icon url")
		}
	} */
	if !clanNameRegex.MatchString(u.Name) {
		return common.Refuse(400, "name_invalid", "Your clans name must contain alphanumerical characters, spaces, or any of _[]-.")
	} else if md.DB.QueryRow("SELECT 1 FROM clans WHERE name = ? AND id != ?", u.Name, c.ID).Scan(new(int)) != sql.ErrNoRows {
		return common.Refuse(403, "name_taken", "Another clan has already taken this name")
	}

	if u.Status < ClanClosed || u.Status > ClanRequestsOpen {
		return common.Refuse(400, "status_invalid", "Choose who may join your clan.")
	}

	if !mayChangeTag(c.Tag, u.Tag) {
		return common.Refuse(400, "tag_invalid", "Your clan's tag must have 1–8 letters, numbers, spaces, or any of _[]-.")
	} else if md.DB.QueryRow("SELECT 1 FROM clans WHERE tag = ? AND id != ?", u.Tag, c.ID).Scan(new(int)) != sql.ErrNoRows {
		return common.Refuse(403, "tag_taken", "Another Clan has already taken this Tag")
	}

	if u.Background != "" && md.User.UserPrivileges&clanBackgroundPrivileges != clanBackgroundPrivileges {
		return common.SimpleResponse(403, "An active subscription is required to set a clan background.")
	}
	if md.User.UserPrivileges&clanBackgroundPrivileges == clanBackgroundPrivileges {
		_, err = md.DB.Exec("UPDATE clans SET name = ?, tag = ?, description = ?, background = ?, status = ? WHERE id = ?", u.Name, u.Tag, u.Description, u.Background, u.Status, c.ID)
	} else {
		_, err = md.DB.Exec("UPDATE clans SET name = ?, tag = ?, description = ?, status = ? WHERE id = ?", u.Name, u.Tag, u.Description, u.Status, c.ID)
	}

	if err != nil {
		md.Err(err)
		return Err500
	}

	md.R.Publish("api:update_clan", strconv.Itoa(c.ID))

	return SingleClanResponse{
		common.ResponseBase{
			Code: 200,
		},
		c,
	}
}

func ClanGenerateInvitePOST(md common.MethodData) common.CodeMessager {
	if md.ID() == 0 {
		return common.SimpleResponse(401, "not authorised")
	}

	var id int
	err := md.DB.QueryRow("SELECT id FROM clans WHERE owner = ?", md.ID()).Scan(&id)
	if err != nil {
		if err == sql.ErrNoRows {
			return common.SimpleResponse(401, "not authorised")
		}
		md.Err(err)
		return Err500
	}

	invite := rs.String(8)
	_, err = md.DB.Exec("UPDATE clans SET invite = ? WHERE id = ?", invite, id)
	if err != nil {
		md.Err(err)
		return Err500
	}

	r := struct {
		common.ResponseBase
		Invite string `json:"invite"`
	}{Invite: invite}
	r.Code = 200
	return r
}

func ClanTransferOwnershipPOST(md common.MethodData) common.CodeMessager {
	if md.ID() == 0 {
		return common.SimpleResponse(401, "not authorised")
	}

	var clan_id int
	if md.DB.QueryRow("SELECT id FROM clans WHERE owner = ?", md.ID()).Scan(&clan_id) == sql.ErrNoRows {
		return common.SimpleResponse(401, "not authorised")
	}

	u := struct {
		NewOwnerUserID int `json:"new_owner_user_id"`
	}{}

	md.Unmarshal(&u)
	if u.NewOwnerUserID <= 0 {
		return common.SimpleResponse(400, "bad user id")
	}

	if md.DB.QueryRow("SELECT 1 FROM users WHERE id = ? AND clan_id = ?", u.NewOwnerUserID, clan_id).Scan(new(int)) == sql.ErrNoRows {
		return common.SimpleResponse(403, "user not in clan")
	}

	_, err := md.DB.Exec("UPDATE clans SET owner = ? WHERE id = ?", u.NewOwnerUserID, clan_id)
	if err != nil {
		md.Err(err)
		return Err500
	}

	return common.SimpleResponse(200, "success")
}

func ClanKickPOST(md common.MethodData) common.CodeMessager {
	if md.ID() == 0 {
		return common.SimpleResponse(401, "not authorised")
	}

	var clan int
	if md.DB.QueryRow("SELECT id FROM clans WHERE owner = ?", md.ID()).Scan(&clan) == sql.ErrNoRows {
		return common.SimpleResponse(401, "not authorised")
	}

	u := struct {
		User int `json:"user"`
	}{}

	md.Unmarshal(&u)

	if u.User == 0 {
		return common.SimpleResponse(400, "bad user id")
	}

	/*if md.DB.QueryRow("SELECT 1 FROM users WHERE id = ? AND clan_id = ?", md.ID()).Scan(new(int)) == sql.ErrNoRows {
		return common.SimpleResponse(401, "not authorised")
	}*/

	result, err := md.DB.Exec("UPDATE users SET clan_id = 0 WHERE id = ? AND clan_id = ?", u.User, clan)
	if err != nil {
		md.Err(err)
		return Err500
	}
	kicked, err := result.RowsAffected()
	if err != nil {
		md.Err(err)
		return Err500
	}
	// Owners can send the id of any player, also of one who isn't in their clan.
	if kicked > 0 {
		announceClanChange(md, u.User)
	}

	return common.SimpleResponse(200, "success")
}

// ClanMembersGET retrieves a clan, by its id or its name, and the people who are in it.
func ClanMembersGET(md common.MethodData) common.CodeMessager {
	type clanMembersData struct {
		Clan
		Background string     `json:"background"`
		Members    []userData `json:"members"`
	}
	cmd := clanMembersData{}
	var err error
	if id := common.Int(md.Query("id")); id != 0 {
		cmd.Clan, err = getClan(id, md)
	} else if name := md.Query("name"); name != "" {
		cmd.Clan, err = getClanByName(name, md)
	} else {
		return ErrMissingField("id|name")
	}
	if err != nil {
		if err == sql.ErrNoRows {
			return errClanNotFound
		}
		md.Err(err)
		return Err500
	}

	cmd.Background, err = shownClanBackground(md, cmd.Clan)
	if err != nil {
		md.Err(err)
		return Err500
	}

	cmd.Members = make([]userData, 0)
	rows, err := md.DB.Query(userFields+" WHERE "+visibleClanMember, cmd.Clan.ID)
	if err != nil {
		if err == sql.ErrNoRows {
			return struct {
				common.ResponseBase
				Clan clanMembersData `json:"clan"`
			}{Clan: cmd}
		}
		md.Err(err)
		return Err500
	}
	defer rows.Close()
	for rows.Next() {
		userDB := userDataDB{}

		err = rows.Scan(&userDB.ID, &userDB.Username, &userDB.RegisteredOn, &userDB.Privileges, &userDB.LatestActivity, &userDB.UsernameAKA, &userDB.Country, &userDB.UserTitle)
		if err != nil {
			md.Err(err)
			return Err500
		}

		var eligibleTitles []eligibleTitle
		eligibleTitles, err = getEligibleTitles(md, userDB.ID, userDB.Privileges)
		if err != nil {
			md.Err(err)
			return Err500
		}

		// Convert to API response format
		a := userData{
			ID:             userDB.ID,
			Username:       userDB.Username,
			UsernameAKA:    userDB.UsernameAKA,
			RegisteredOn:   userDB.RegisteredOn,
			Privileges:     userDB.Privileges,
			LatestActivity: userDB.LatestActivity,
			Country:        userDB.Country,
		}

		a.UserTitle = resolveUserTitle(userDB.UserTitle, eligibleTitles)

		cmd.Members = append(cmd.Members, a)
	}
	res := struct {
		common.ResponseBase
		Clan clanMembersData `json:"clan"`
	}{Clan: cmd}
	res.ResponseBase.Code = 200
	return res
}

// clanBackgroundPrivileges is what a clan's owner needs for its background: Akatsuki+.
const clanBackgroundPrivileges = common.UserPrivilegeDonor | common.UserPrivilegePremium

// shownClanBackground returns the address of the picture that a clan's owner chose, or nothing if there is none or the
// owner doesn't have Akatsuki+ anymore. It's still saved then, and comes back with the next subscription.
func shownClanBackground(md common.MethodData, clan Clan) (string, error) {
	var background string
	err := md.DB.QueryRow(`
		SELECT clans.background FROM clans
		INNER JOIN users ON users.id = clans.owner
		WHERE clans.id = ? AND users.privileges & ? = ?`,
		clan.ID, uint64(clanBackgroundPrivileges), uint64(clanBackgroundPrivileges)).Scan(&background)
	if err == sql.ErrNoRows {
		return "", nil
	}
	// The column's default is a space.
	return strings.TrimSpace(background), err
}

func getClan(id int, md common.MethodData) (Clan, error) {
	c := Clan{}
	if id == 0 {
		return c, nil // lol?
	}
	err := md.DB.QueryRow("SELECT id, name, description, tag, icon, owner, status FROM clans WHERE id = ?", id).Scan(&c.ID, &c.Name, &c.Description, &c.Tag, &c.Icon, &c.Owner, &c.Status)

	return c, err
}

func getClanByName(name string, md common.MethodData) (Clan, error) {
	c := Clan{}
	err := md.DB.QueryRow("SELECT id, name, description, tag, icon, owner, status FROM clans WHERE name = ?", name).Scan(&c.ID, &c.Name, &c.Description, &c.Tag, &c.Icon, &c.Owner, &c.Status)

	return c, err
}

// mayChangeTag says whether a clan may change its tag to another. A new tag has to be one that creating a clan accepts.
// Tags from before that rule stay, as long as they don't change.
func mayChangeTag(current string, wanted string) bool {
	return wanted == current || clanTagRegex.MatchString(wanted)
}
