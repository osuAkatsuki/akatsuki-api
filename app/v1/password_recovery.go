package v1

import (
	"database/sql"
	"strings"
	"time"

	"golang.org/x/exp/slog"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/limits"
	"github.com/osuAkatsuki/akatsuki-api/common/mail"
)

const (
	passwordResetLifetime          = mail.PasswordResetWindow
	passwordResetsPerAddressAndDay = 10
)

// The answer is always the same, so that it doesn't reveal which accounts exist.
var recoveryRequested = common.SimpleResponse(200, "If your account is eligible for password recovery, you will receive an email shortly.")

var errRecoveryKeyUnknown = common.Refuse(404, "unknown_key", "That key could not be found. Perhaps it expired?")

func requiresManualPasswordRecovery(userID int, privileges common.UserPrivileges) bool {
	// Aika requires manual recovery even when its staff privileges are removed.
	const aikaUserID = 999
	const playerPrivileges = common.UserPrivilegePublic | common.UserPrivilegeNormal |
		common.UserPrivilegeDonor | common.UserPrivilegePendingVerification | common.UserPrivilegePremium

	// Any additional privilege, including newly introduced staff flags, requires manual recovery.
	return userID == aikaUserID || privileges&^playerPrivileges != 0
}

// PasswordRecoveryPOST sends somebody who forgot their password an email with a link.
func PasswordRecoveryPOST(md common.MethodData) common.CodeMessager {
	if md.ID() != 0 {
		return common.Refuse(409, "already_logged_in", "You're already logged in.")
	}
	var request struct {
		// Username can also be an email address.
		Username string `json:"username"`
		Captcha  string `json:"captcha"`
	}
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	if !solvesCaptcha(md, request.Captcha) {
		return common.Refuse(422, "wrong_captcha", "The captcha is invalid.")
	}

	var user struct {
		ID         int
		Username   string
		Email      string
		Privileges uint64
	}
	entered := common.SafeUsername(strings.TrimSpace(request.Username))
	if !isASCII(entered) { // The columns can't be compared with anything else.
		return recoveryRequested
	}
	var err error
	if strings.Contains(request.Username, "@") {
		err = md.DB.Get(&user, "SELECT id, username, email, privileges FROM users WHERE email = ?", entered)
	} else {
		err = md.DB.Get(&user, "SELECT id, username, email, privileges FROM users WHERE username_safe = ?", entered)
	}
	if err == sql.ErrNoRows {
		return recoveryRequested
	}
	if err != nil {
		md.Err(err)
		return Err500
	}

	// Protected accounts still receive recovery emails so use of their tokens can be observed.
	// Redemption silently revokes those tokens without changing the password.
	privileges := common.UserPrivileges(user.Privileges)
	manual := requiresManualPasswordRecovery(user.ID, privileges)
	if privileges&(common.UserPrivilegeNormal|common.UserPrivilegePendingVerification) == 0 && !manual {
		return recoveryRequested
	}

	resets, err := limits.Count(md.R, "hanayo:password_resets:"+limits.Network(md.ClientIP()), 24*time.Hour)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if resets > passwordResetsPerAddressAndDay {
		return recoveryRequested
	}
	email, err := mail.Reserve(md.R, mail.PasswordReset, user.ID)
	if err == mail.ErrTooMany {
		return recoveryRequested
	}
	if err != nil {
		md.Err(err)
		return Err500
	}

	key := common.RandomString(50)
	err = inTransaction(md, func(tx *sql.Tx) error {
		// Requests for the same account wait for each other.
		if err := tx.QueryRow("SELECT 1 FROM users WHERE id = ? FOR UPDATE", user.ID).Scan(new(int)); err != nil {
			return err
		}
		if err := revokeRecoveries(tx, user.ID); err != nil {
			return err
		}
		_, err := tx.Exec(`
			INSERT INTO password_recovery (user_id, token, created_at, status)
			VALUES (?, ?, ?, 'unused')`, user.ID, key, time.Now().UTC())
		return err
	})
	if err != nil {
		md.Err(err)
		return Err500
	}
	// Waiting for it would reveal that there is an account.
	email.SendInBackground(user.Email, user.Username, common.GetSettings().WEBSITE_URL+"/pwreset/continue?k="+key, language(md))
	if manual {
		logProtectedRecovery(md, "request", 0, user.ID)
	}
	return recoveryRequested
}

type recovery struct {
	ID         int64
	UserID     int
	Username   string
	Privileges uint64
	CreatedAt  time.Time
}

// findRecovery returns nil if the key doesn't work, or not anymore.
func findRecovery(md common.MethodData, key string) (*recovery, error) {
	var r recovery
	err := md.DB.Get(&r, `
		SELECT password_recovery.id, users.id AS user_id, users.username, users.privileges, password_recovery.created_at
		FROM password_recovery INNER JOIN users ON users.id = password_recovery.user_id
		WHERE password_recovery.token = ? AND password_recovery.status = 'unused'
		LIMIT 1`, key)
	if err == sql.ErrNoRows || err == nil && time.Now().After(r.CreatedAt.Add(passwordResetLifetime)) {
		return nil, nil
	}
	return &r, err
}

type recoveryResponse struct {
	common.ResponseBase
	Username string `json:"username"`
}

// PasswordRecoveryGET tells whose password the key from an email is for.
func PasswordRecoveryGET(md common.MethodData) common.CodeMessager {
	found, err := findRecovery(md, md.Query("key"))
	if err != nil {
		md.Err(err)
		return Err500
	}
	if found == nil {
		return errRecoveryKeyUnknown
	}
	if requiresManualPasswordRecovery(found.UserID, common.UserPrivileges(found.Privileges)) {
		logProtectedRecovery(md, "view", found.ID, found.UserID)
	}
	return recoveryResponse{common.ResponseBase{Code: 200}, found.Username}
}

// PasswordRecoveryFinishPOST sets a new password with the key from an email.
func PasswordRecoveryFinishPOST(md common.MethodData) common.CodeMessager {
	var request struct {
		Key      string `json:"key"`
		Password string `json:"password"`
	}
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	found, err := findRecovery(md, request.Key)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if found == nil {
		return errRecoveryKeyUnknown
	}
	if refusal := checkPassword(request.Password); refusal != nil {
		return refusal
	}

	manual, used := false, false
	err = inTransaction(md, func(tx *sql.Tx) error {
		// Recheck under a lock: the account may have gained staff permissions since the token lookup.
		var privileges uint64
		if err := tx.QueryRow("SELECT privileges FROM users WHERE id = ? FOR UPDATE", found.UserID).Scan(&privileges); err != nil {
			return err
		}
		manual = requiresManualPasswordRecovery(found.UserID, common.UserPrivileges(privileges))
		status, usedAt := "used", sql.NullTime{Time: time.Now().UTC(), Valid: true}
		if manual {
			status, usedAt.Valid = "revoked", false
		}
		result, err := tx.Exec(`
			UPDATE password_recovery SET status = ?, used_at = ?
			WHERE id = ? AND status = 'unused' AND created_at >= ?`,
			status, usedAt, found.ID, time.Now().UTC().Add(-passwordResetLifetime))
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		used = changed == 1
		if !used || manual {
			return nil
		}
		return changePassword(tx, found.UserID, request.Password)
	})
	if err != nil {
		md.Err(err)
		return Err500
	}
	if !used {
		return errRecoveryKeyUnknown
	}
	if manual {
		logProtectedRecovery(md, "redeem, and the password wasn't changed", found.ID, found.UserID)
	}
	return common.SimpleResponse(200, "The password was changed.")
}

func logProtectedRecovery(md common.MethodData, stage string, recoveryID int64, userID int) {
	slog.Warn("Password recovery for a protected account", "stage", stage, "reset_id", recoveryID, "user_id", userID,
		"client_ip", md.ClientIP(), "user_agent", string(md.Ctx.UserAgent()))
}

// changePassword also takes the account away from everybody who got into it in any other way.
func changePassword(tx executor, userID int, password string) error {
	if err := savePassword(tx, userID, password); err != nil {
		return err
	}
	for _, query := range []string{
		"DELETE FROM tokens WHERE user = ?",
		"DELETE FROM remember WHERE userid = ?",
		"DELETE FROM irc_tokens WHERE userid = ?",
	} {
		if _, err := tx.Exec(query, userID); err != nil {
			return err
		}
	}
	return revokeRecoveries(tx, userID)
}

// revokeRecoveries makes the links in all emails that were sent before useless.
func revokeRecoveries(tx executor, userID int) error {
	_, err := tx.Exec("UPDATE password_recovery SET status = 'revoked' WHERE user_id = ? AND status = 'unused'", userID)
	return err
}

// inTransaction keeps what was done if there is no error.
func inTransaction(md common.MethodData, do func(tx *sql.Tx) error) error {
	tx, err := md.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := do(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// language returns the code of the language that the website is in. It sends it as the only one.
func language(md common.MethodData) string {
	return string(md.Ctx.Request.Header.Peek("Accept-Language"))
}
