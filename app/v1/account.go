package v1

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/limits"
	"github.com/osuAkatsuki/akatsuki-api/common/mail"
	"github.com/osuAkatsuki/akatsuki-api/common/passwords"
)

var errTooManyPasswordChecks = common.Refuse(429, "too_many_password_checks", "You've tried this too often. Please try again in an hour.")

var errWrongPassword = common.Refuse(403, "wrong_password", "Wrong password.")

// checkOwnPassword returns the hash of the player's password, or a refusal if they entered another one.
func checkOwnPassword(md common.MethodData, password string) (hash string, refusal common.CodeMessager) {
	allowed, err := limits.AllowPasswordCheck(md.R, md.ID())
	if err != nil {
		md.Err(err)
		return "", Err500
	}
	if !allowed {
		return "", errTooManyPasswordChecks
	}
	if err := md.DB.Get(&hash, "SELECT password_md5 FROM users WHERE id = ?", md.ID()); err != nil {
		md.Err(err)
		return "", Err500
	}
	if !passwords.Matches(hash, password) {
		return "", errWrongPassword
	}
	return hash, nil
}

// lockPassword tells if the password is still the one that was checked, and keeps it from changing until the
// transaction is done.
func lockPassword(tx *sql.Tx, userID int, checkedHash string) (unchanged bool, err error) {
	var hash string
	err = tx.QueryRow("SELECT password_md5 FROM users WHERE id = ? FOR UPDATE", userID).Scan(&hash)
	return hash == checkedHash, err
}

// UsersSelfCredentialsPOST changes the email address, the password, or both.
func UsersSelfCredentialsPOST(md common.MethodData) common.CodeMessager {
	var request struct {
		CurrentPassword string `json:"current_password"`
		Email           string `json:"email"`
		NewPassword     string `json:"new_password"`
	}
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	checkedHash, refusal := checkOwnPassword(md, request.CurrentPassword)
	if refusal != nil {
		return refusal
	}
	if request.NewPassword != "" {
		if refusal := checkPassword(request.NewPassword); refusal != nil {
			return refusal
		}
	}

	var user struct {
		Username string
		Email    string
	}
	if err := md.DB.Get(&user, "SELECT username, email FROM users WHERE id = ?", md.ID()); err != nil {
		md.Err(err)
		return Err500
	}
	email := strings.ToLower(strings.TrimSpace(request.Email))
	emailChanges := email != "" && email != user.Email
	var notice mail.Permit
	if emailChanges {
		if taken, err := exists(md.DB, "SELECT 1 FROM users WHERE email = ?", email); err != nil {
			md.Err(err)
			return Err500
		} else if taken {
			return common.Refuse(409, "email_taken", "This email is already in use.")
		}
		if !isValidEmail(email) {
			return common.Refuse(422, "wrong_email", "Please use a valid email address.")
		}
		var err error
		notice, err = mail.Reserve(md.R, mail.EmailChanged, md.ID())
		if err == mail.ErrTooMany {
			return common.Refuse(429, "too_many_email_changes", "You can only change your email address a few times a day. Please try again tomorrow.")
		}
		if err != nil {
			md.Err(err)
			return Err500
		}
	}

	var newSession string
	err := inTransaction(md, func(tx *sql.Tx) error {
		if unchanged, err := lockPassword(tx, md.ID(), checkedHash); err != nil {
			return err
		} else if !unchanged {
			refusal = errWrongPassword
			return nil
		}
		if emailChanges {
			if _, err := tx.Exec("UPDATE users SET email = ? WHERE id = ?", email, md.ID()); err != nil {
				return err
			}
			if err := addNote(tx, md.ID(), fmt.Sprintf("Email changed (self): %s -> %s", user.Email, email)); err != nil {
				return err
			}
			if err := revokeRecoveries(tx, md.ID()); err != nil {
				return err
			}
		}
		if request.NewPassword == "" {
			return nil
		}
		if err := changePassword(tx, md.ID(), request.NewPassword); err != nil {
			return err
		}
		var err error
		newSession, err = createSession(md, tx, md.ID())
		return err
	})
	if isDuplicate(err) {
		return common.Refuse(409, "email_taken", "This email is already in use.")
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	if refusal != nil {
		return refusal
	}
	if newSession != "" {
		setCookie(md, sessionCookie, newSession, sessionLifetime)
	}
	if emailChanges {
		// The owner should know, in case somebody else is using their account.
		notice.SendInBackground(user.Email, user.Username, common.GetSettings().WEBSITE_URL+"/discord", language(md))
	}
	return common.SimpleResponse(200, "Your settings have been saved.")
}

// UsersSelfUsernamePOST renames a player. Supporters can do that as often as they want, others once.
func UsersSelfUsernamePOST(md common.MethodData) common.CodeMessager {
	var request struct {
		Username string `json:"username"`
	}
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	username := strings.TrimSpace(request.Username)
	if refusal := checkUsername(username); refusal != nil {
		return refusal
	}
	supporter := md.User.UserPrivileges&common.UserPrivilegeDonor != 0

	refusal := common.CodeMessager(nil)
	err := inTransaction(md, func(tx *sql.Tx) error {
		var before string
		var hasFreeChange bool
		if err := tx.QueryRow("SELECT username, has_free_username_change FROM users WHERE id = ? FOR UPDATE", md.ID()).
			Scan(&before, &hasFreeChange); err != nil {
			return err
		}
		if !supporter && !hasFreeChange {
			refusal = common.Refuse(403, "no_free_username_change", "You have already used your free username change.")
			return nil
		}
		err := tx.QueryRow("SELECT 1 FROM users WHERE username_safe = ?", common.SafeUsername(username)).Scan(new(int))
		if err == nil {
			refusal = common.Refuse(409, "username_taken", "Username taken.")
			return nil
		}
		if err != sql.ErrNoRows {
			return err
		}
		if _, err := tx.Exec("UPDATE users SET username = ?, username_safe = ?, has_free_username_change = ? WHERE id = ?",
			username, common.SafeUsername(username), supporter && hasFreeChange, md.ID()); err != nil {
			return err
		}
		reason := "used free change"
		if supporter {
			reason = "donor"
		}
		return addNote(tx, md.ID(), fmt.Sprintf("Username change (self: %s): %s -> %s", reason, before, username))
	})
	if isDuplicate(err) {
		return common.Refuse(409, "username_taken", "Username taken.")
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	if refusal != nil {
		return refusal
	}
	md.R.Publish("api:change_username", strconv.Itoa(md.ID()))
	return common.SimpleResponse(200, "Username changed.")
}

// addNote leaves a note about a player, which only staff can see.
func addNote(db executor, userID int, note string) error {
	_, err := db.Exec("UPDATE users SET notes = CONCAT(COALESCE(notes, ''), CONVERT(? USING utf8mb4)) WHERE id = ?",
		"\n["+time.Now().Format("2006-01-02")+"] "+note, userID)
	return err
}

type ircTokenResponse struct {
	common.ResponseBase
	// Token is only shown now. We store its hash.
	Token string `json:"token"`
}

// UsersSelfIRCTokenPOST makes a new token for the chat over IRC. The old one stops working.
func UsersSelfIRCTokenPOST(md common.MethodData) common.CodeMessager {
	token := common.RandomString(32)
	err := inTransaction(md, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM irc_tokens WHERE userid = ?", md.ID()); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO irc_tokens (userid, token) VALUES (?, ?)", md.ID(), passwords.MD5(token))
		return err
	})
	if err != nil {
		md.Err(err)
		return Err500
	}
	return ircTokenResponse{common.ResponseBase{Code: 200}, token}
}
