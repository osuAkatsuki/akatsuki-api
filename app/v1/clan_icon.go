package v1

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/storage"
)

var errNotClanOwner = common.Refuse(403, "not_clan_owner", "Only the owner of a clan can change its icon.")

// ClansSelfIconPOST saves the image in the body as the icon of the clan that the player owns.
func ClansSelfIconPOST(md common.MethodData) common.CodeMessager {
	var clanID int
	err := md.DB.QueryRow("SELECT id FROM clans WHERE owner = ?", md.ID()).Scan(&clanID)
	if err == sql.ErrNoRows {
		return errNotClanOwner
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	icon, refusal := uploadedPNGWithin(md, clanIconSide)
	if refusal != nil {
		return refusal
	}
	// The file is only replaced once the clan's owner is certain and the upload is recorded, and the record stays only if
	// the file was replaced.
	err = inTransaction(md, func(tx *sql.Tx) error {
		err := tx.QueryRow("SELECT id FROM clans WHERE id = ? AND owner = ? FOR UPDATE", clanID, md.ID()).Scan(&clanID)
		if err == sql.ErrNoRows {
			refusal = errNotClanOwner
			return err
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE clans SET icon = ? WHERE id = ?", clanIconURL(clanID, time.Now()), clanID); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO clan_icon_uploads (clan_id, uploaded_by_user_id) VALUES (?, ?)", clanID, md.ID()); err != nil {
			return err
		}
		return storage.Put(fmt.Sprintf("clan-icons/%d.png", clanID), "image/png", icon)
	})
	if refusal != nil {
		return refusal
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	return common.SimpleResponse(200, "Your clan's icon was changed.")
}

// clanIconURL is where assets-service serves a clan's uploaded icon. The time makes browsers load a new one.
func clanIconURL(clanID int, uploaded time.Time) string {
	return fmt.Sprintf("https://a.akatsuki.gg/clan-icons/%d.png?v=%d", clanID, uploaded.Unix())
}
