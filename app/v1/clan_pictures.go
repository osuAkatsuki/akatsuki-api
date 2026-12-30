package v1

import (
	"database/sql"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/assets"
)

var errNotClanOwner = common.Refuse(403, "not_clan_owner", "Only a clan's owner can do this.")

// ClansSelfIconPOST makes the image in the body the icon of the player's clan.
func ClansSelfIconPOST(md common.MethodData) common.CodeMessager {
	clanID, refusal := clanOwnedBy(md)
	if refusal != nil {
		return refusal
	}
	if err := assets.ChangeClanIcon(clanID, md.ID(), md.Ctx.PostBody(), senderOf(md)); err != nil {
		return refuseUpload(md, err)
	}
	return common.SimpleResponse(200, "Your clan's icon was changed.")
}

// ClansSelfBackgroundPOST makes the image in the body the background of the player's clan.
func ClansSelfBackgroundPOST(md common.MethodData) common.CodeMessager {
	if md.User.UserPrivileges&clanBackgroundPrivileges != clanBackgroundPrivileges {
		return errNotSupporter
	}
	clanID, refusal := clanOwnedBy(md)
	if refusal != nil {
		return refusal
	}
	if err := assets.ChangeClanBackground(clanID, md.ID(), md.Ctx.PostBody(), senderOf(md)); err != nil {
		return refuseUpload(md, err)
	}
	return common.SimpleResponse(200, "Your clan's background was changed.")
}

// ClansSelfIconDeletePOST leaves the player's clan without an icon.
func ClansSelfIconDeletePOST(md common.MethodData) common.CodeMessager {
	if _, err := md.DB.Exec("UPDATE clans SET icon_upload_id = NULL WHERE owner = ?", md.ID()); err != nil {
		md.Err(err)
		return Err500
	}
	return common.SimpleResponse(200, "Your clan has no icon anymore.")
}

// ClansSelfBackgroundDeletePOST leaves the player's clan without a background. That also works without Akatsuki+.
func ClansSelfBackgroundDeletePOST(md common.MethodData) common.CodeMessager {
	if _, err := md.DB.Exec("UPDATE clans SET background_upload_id = NULL WHERE owner = ?", md.ID()); err != nil {
		md.Err(err)
		return Err500
	}
	return common.SimpleResponse(200, "Your clan has no background anymore.")
}

func clanOwnedBy(md common.MethodData) (clanID int, refusal common.CodeMessager) {
	err := md.DB.QueryRow("SELECT id FROM clans WHERE owner = ?", md.ID()).Scan(&clanID)
	if err == sql.ErrNoRows {
		return 0, errNotClanOwner
	}
	if err != nil {
		md.Err(err)
		return 0, Err500
	}
	return clanID, nil
}
