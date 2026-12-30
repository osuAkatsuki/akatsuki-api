package v1

import (
	"database/sql"
	"regexp"
	"strings"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

var clanTagRegex = regexp.MustCompile(`^[A-Za-z0-9 _\[\]-]{1,8}$`)

type ownClan struct {
	Clan
	// BackgroundURLs is null if the clan has none.
	BackgroundURLs *common.BackgroundURLs `json:"background_urls"`
	// Background is the large one, or empty. TODO: remove it once the website doesn't require it anymore.
	Background string `json:"background"`
	Invite     string `json:"invite"`
}

type ownClanResponse struct {
	common.ResponseBase
	// Clan is null for players who don't own one.
	Clan *ownClan `json:"clan"`
}

// ClansSelfGET returns the clan that the player owns, with what only its owner may see.
func ClansSelfGET(md common.MethodData) common.CodeMessager {
	r := ownClanResponse{ResponseBase: common.ResponseBase{Code: 200}}
	var c ownClan
	err := md.DB.QueryRow(`
		SELECT id, name, tag, description, icon_upload_id, owner, status, background_upload_id, invite
		FROM clans
		WHERE owner = ?
		LIMIT 1`, md.ID()).Scan(
		&c.ID, &c.Name, &c.Tag, &c.Description, &c.Icon, &c.Owner, &c.Status, &c.BackgroundURLs, &c.Invite)
	if err == sql.ErrNoRows {
		return r
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	if c.BackgroundURLs != nil {
		c.Background = c.BackgroundURLs.Large
	}
	r.Clan = &c
	return r
}

type createdClanResponse struct {
	common.ResponseBase
	ClanID int64 `json:"clan_id"`
}

// ClanCreatePOST makes a clan that the player owns.
func ClanCreatePOST(md common.MethodData) common.CodeMessager {
	var request struct {
		Name        string `json:"name"`
		Tag         string `json:"tag"`
		Description string `json:"description"`
	}
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	settings, err := systemSettings(md.DB, "ccreation_enabled")
	if err != nil {
		md.Err(err)
		return Err500
	}
	if settings["ccreation_enabled"].Int == 0 {
		return common.Refuse(403, "closed", "It's not possible to create a clan at the moment.")
	}
	name, tag := strings.TrimSpace(request.Name), strings.TrimSpace(request.Tag)
	if !clanNameRegex.MatchString(name) {
		return common.Refuse(422, "name_invalid", "Clan names have 2 to 15 letters, numbers, spaces, or any of '_[]-.")
	}
	if !clanTagRegex.MatchString(tag) {
		return common.Refuse(422, "tag_invalid", "Clan tags have 1 to 8 letters, numbers, spaces, or any of _[]-.")
	}

	refusal := common.CodeMessager(nil)
	var clanID int64
	err = inTransaction(md, func(tx *sql.Tx) error {
		var current int
		if err := tx.QueryRow("SELECT clan_id FROM users WHERE id = ? FOR UPDATE", md.ID()).Scan(&current); err != nil {
			return err
		}
		if current != 0 {
			refusal = common.Refuse(409, "already_in_a_clan", "You're already in a clan.")
			return nil
		}
		var nameTaken, tagTaken bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM clans WHERE name = ?), EXISTS (SELECT 1 FROM clans WHERE tag = ?)", name, tag).
			Scan(&nameTaken, &tagTaken); err != nil {
			return err
		}
		if nameTaken {
			refusal = common.Refuse(409, "name_taken", "A clan with that name already exists.")
			return nil
		}
		if tagTaken {
			refusal = common.Refuse(409, "tag_taken", "A clan with that tag already exists.")
			return nil
		}
		result, err := tx.Exec(`
			INSERT INTO clans (name, description, tag, owner, invite, status)
			VALUES (?, ?, ?, ?, ?, ?)`,
			name, common.WithoutOldDomain(request.Description), tag, md.ID(), common.RandomString(8), ClanInviteOnly)
		if err != nil {
			return err
		}
		if clanID, err = result.LastInsertId(); err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE users SET clan_id = ? WHERE id = ?", clanID, md.ID())
		return err
	})
	if isDuplicate(err) {
		return common.Refuse(409, "name_taken", "A clan with that name already exists.")
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	if refusal != nil {
		return refusal
	}
	announceClanChange(md, md.ID())
	return createdClanResponse{common.ResponseBase{Code: 200}, clanID}
}
