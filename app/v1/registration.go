package v1

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-email-validator/go-email-validator/pkg/ev"
	"github.com/go-email-validator/go-email-validator/pkg/ev/contains"
	"github.com/go-email-validator/go-email-validator/pkg/ev/disposable"
	"github.com/go-email-validator/go-email-validator/pkg/ev/evmail"
	"github.com/go-email-validator/go-email-validator/pkg/ev/role"
	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/passwords"
)

const unknownCountry = "XX"

// playableModes are all modes that have statistics, as user_stats stores them.
var playableModes = []int{0, 1, 2, 3, 4, 5, 6, 8}

type registrationResponse struct {
	common.ResponseBase
	Open bool `json:"open"`
	// KeyNeeded is true while only people with an invitation can register.
	KeyNeeded bool `json:"key_needed"`
	// HasAccount is true if the visitor's address or browser belongs to an account.
	HasAccount bool `json:"has_account"`
}

// RegistrationGET tells if the visitor can register.
func RegistrationGET(md common.MethodData) common.CodeMessager {
	r := registrationResponse{ResponseBase: common.ResponseBase{Code: 200}}
	settings, err := systemSettings(md.DB, "registrations_enabled", "regkey_required")
	if err != nil {
		md.Err(err)
		return Err500
	}
	r.Open = settings["registrations_enabled"].Int != 0
	r.KeyNeeded = settings["regkey_required"].Int != 0
	err = md.DB.Get(&r.HasAccount, `
		SELECT EXISTS (SELECT 1 FROM ip_user WHERE ip = ?) OR
		       EXISTS (SELECT 1 FROM identity_tokens WHERE token = ?)`,
		md.ClientIP(), string(md.Ctx.Request.Header.Cookie(identityCookie)))
	if err != nil {
		md.Err(err)
		return Err500
	}
	return r
}

type registrationRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Captcha  string `json:"captcha"`
	Key      string `json:"key"`
}

type registeredResponse struct {
	common.ResponseBase
	UserID int64 `json:"user_id"`
}

// RegistrationPOST makes a new account. It has to be verified by logging in with the game.
func RegistrationPOST(md common.MethodData) common.CodeMessager {
	if md.ID() != 0 {
		return common.Refuse(409, "already_logged_in", "You're already logged in.")
	}
	var request registrationRequest
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	settings, err := systemSettings(md.DB, "registrations_enabled", "regkey_required")
	if err != nil {
		md.Err(err)
		return Err500
	}
	if settings["registrations_enabled"].Int == 0 {
		return common.Refuse(403, "closed", "It's not possible to register at the moment.")
	}

	username := strings.TrimSpace(request.Username)
	email := strings.ToLower(strings.TrimSpace(request.Email))
	if refusal := checkUsername(username); refusal != nil {
		return refusal
	}
	if strings.Contains(username, "_") && strings.Contains(username, " ") {
		return common.Refuse(422, "username_mixes_underscores_and_spaces", "A username can't contain both underscores and spaces.")
	}
	if settings["regkey_required"].Int != 0 {
		valid, err := exists(md.DB, "SELECT 1 FROM beta_keys WHERE beta_key = ?", request.Key)
		if err != nil {
			md.Err(err)
			return Err500
		}
		if !valid {
			return common.Refuse(422, "wrong_key", "Please pass a valid key.")
		}
	}
	if !isValidEmail(email) {
		return common.Refuse(422, "wrong_email", "Please use a valid email address.")
	}
	if refusal := checkPassword(request.Password); refusal != nil {
		return refusal
	}
	// This comes before anything that tells if somebody has an account.
	if !solvesCaptcha(md, request.Captcha) {
		return common.Refuse(422, "wrong_captcha", "The captcha is invalid.")
	}
	if taken, err := exists(md.DB, "SELECT 1 FROM users WHERE username_safe = ?", common.SafeUsername(username)); err != nil {
		md.Err(err)
		return Err500
	} else if taken {
		return common.Refuse(409, "username_taken", "A user with that username already exists.")
	}
	if taken, err := exists(md.DB, "SELECT 1 FROM users WHERE email = ?", email); err != nil {
		md.Err(err)
		return Err500
	} else if taken {
		// Saying why would reveal who has an account.
		return common.Refuse(409, "not_possible", "We could not register this account with those details.")
	}

	userID, err := createUser(md.DB, username, email, request.Password)
	if isDuplicate(err) { // Somebody else was faster.
		return common.Refuse(409, "username_taken", "A user with that username already exists.")
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	rememberIdentity(md, int(userID))
	if err := logAddress(md, int(userID)); err != nil {
		md.Err(err)
	}
	md.R.Incr("ripple:registered_users")
	return registeredResponse{common.ResponseBase{Code: 200}, userID}
}

func createUser(db *sqlx.DB, username string, email string, password string) (int64, error) {
	hash, err := passwords.Hash(password)
	if err != nil {
		return 0, err
	}
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	result, err := tx.Exec(`
		INSERT INTO users (username, username_safe, password_md5, email, register_datetime, privileges, latest_activity)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		username, common.SafeUsername(username), hash, email, now, uint64(common.UserPrivilegePendingVerification), now)
	if err != nil {
		return 0, err
	}
	userID, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, mode := range playableModes {
		if _, err := tx.Exec("INSERT INTO user_stats (user_id, mode) VALUES (?, ?)", userID, mode); err != nil {
			return 0, err
		}
	}
	return userID, tx.Commit()
}

type verificationResponse struct {
	common.ResponseBase
	Username string `json:"username"`
	Verified bool   `json:"verified"`
	// Allowed is false if the game found out that the person had an account already.
	Allowed bool `json:"allowed"`
}

// RegistrationVerificationGET tells if a new account was verified. Only the browser that made it may ask.
func RegistrationVerificationGET(md common.MethodData) common.CodeMessager {
	userID := common.Int(md.Query("user_id"))
	var username string
	var privileges uint64
	err := md.DB.QueryRow(`
		SELECT users.username, users.privileges
		FROM identity_tokens INNER JOIN users ON users.id = identity_tokens.userid
		WHERE identity_tokens.token = ? AND users.id = ?
		LIMIT 1`, string(md.Ctx.Request.Header.Cookie(identityCookie)), userID).Scan(&username, &privileges)
	if err == sql.ErrNoRows {
		return common.Refuse(403, "not_yours", "This isn't your account.")
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	return verificationResponse{
		ResponseBase: common.ResponseBase{Code: 200},
		Username:     username,
		Verified:     common.UserPrivileges(privileges)&common.UserPrivilegePendingVerification == 0,
		Allowed:      common.UserPrivileges(privileges)&common.UserPrivilegeNormal != 0,
	}
}

// isDuplicate tells if something wasn't saved because its name, for example, is taken.
func isDuplicate(err error) bool {
	const duplicateEntry = 1062
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == duplicateEntry
}

// exists tells if a query that selects 1 finds anything.
func exists(db *sqlx.DB, query string, args ...interface{}) (bool, error) {
	err := db.QueryRow(query, args...).Scan(new(int))
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

type systemSetting struct {
	Name string `db:"name"`
	Int  int    `db:"value_int"`
	Text string `db:"value_string"`
}

func systemSettings(db *sqlx.DB, names ...string) (map[string]systemSetting, error) {
	query, args, err := sqlx.In("SELECT name, value_int, value_string FROM system_settings WHERE name IN (?)", names)
	if err != nil {
		return nil, err
	}
	var rows []systemSetting
	if err := db.Select(&rows, query, args...); err != nil {
		return nil, err
	}
	settings := make(map[string]systemSetting, len(rows))
	for _, row := range rows {
		settings[row.Name] = row
	}
	return settings, nil
}

var usernameRegex = regexp.MustCompile(`^[A-Za-z0-9 _\[\]-]{2,15}$`)

// checkUsername returns nil if a player may be called like this.
func checkUsername(username string) common.CodeMessager {
	if !usernameRegex.MatchString(username) {
		return common.Refuse(422, "username_invalid", "Usernames have 2 to 15 letters, numbers, spaces, or any of _[]-.")
	}
	if forbiddenUsernames[common.SafeUsername(username)] {
		return common.Refuse(422, "username_forbidden", "You are not allowed to pick that username.")
	}
	return nil
}

// checkPassword returns nil if a password is good enough.
func checkPassword(password string) common.CodeMessager {
	switch problem := passwords.Check(password); problem {
	case passwords.TooShort:
		return common.Refuse(422, string(problem), "Passwords must be at least 8 characters long.")
	case passwords.TooCommon:
		return common.Refuse(422, string(problem), "This is one of the most common passwords on the internet.")
	}
	return nil
}

func savePassword(db executor, userID int, password string) error {
	hash, err := passwords.Hash(password)
	if err != nil {
		return err
	}
	_, err = db.Exec("UPDATE users SET password_md5 = ? WHERE id = ?", hash, userID)
	return err
}

// The addresses aren't asked if they exist, because that caused problems.
var emailValidator = ev.NewDepBuilder(ev.ValidatorMap{
	ev.RoleValidatorName:       ev.NewRoleValidator(role.NewRBEASetRole()),
	ev.DisposableValidatorName: ev.NewDisposableValidator(contains.NewFunc(disposable.MailChecker)),
	ev.SyntaxValidatorName:     ev.NewSyntaxValidator(),
	ev.MXValidatorName:         ev.DefaultNewMXValidator(),
}).Build()

func isValidEmail(email string) bool {
	return isASCII(email) && !common.IsAtOldDomain(email) && !strings.ContainsAny(email, "\"<>") &&
		emailValidator.Validate(ev.NewInput(evmail.FromString(email))).IsValid()
}

// solvesCaptcha is always true without a key, as in development.
func solvesCaptcha(md common.MethodData, answer string) bool {
	secret := common.GetSettings().RECAPTCHA_SECRET_KEY
	if secret == "" {
		return true
	}
	response, err := outsideServices.PostForm("https://www.google.com/recaptcha/api/siteverify",
		url.Values{"secret": {secret}, "response": {answer}, "remoteip": {md.ClientIP()}})
	if err != nil {
		md.Err(err)
		return false
	}
	defer response.Body.Close()
	var result struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		md.Err(err)
		return false
	}
	return result.Success
}

func logAddress(md common.MethodData, userID int) error {
	_, err := md.DB.Exec(`
		INSERT INTO ip_user (userid, ip, occurencies) VALUES (?, ?, '1')
		ON DUPLICATE KEY UPDATE occurencies = occurencies + 1`, userID, md.ClientIP())
	return err
}

// saveCountry finds out where a player is by their address.
func saveCountry(md common.MethodData, userID int) error {
	response, err := outsideServices.Get(common.GetSettings().IP_LOOKUP_URL + "/json/" + url.PathEscape(md.ClientIP()))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var location struct {
		CountryCode string `json:"countryCode"`
	}
	if response.StatusCode != http.StatusOK {
		return errors.New("the location of an address couldn't be looked up: " + response.Status)
	}
	if err := json.NewDecoder(response.Body).Decode(&location); err != nil {
		return err
	}
	if len(location.CountryCode) != 2 {
		return nil // Private addresses, for example, have no country.
	}
	_, err = md.DB.Exec("UPDATE users SET country = ? WHERE id = ?", location.CountryCode, userID)
	return err
}
