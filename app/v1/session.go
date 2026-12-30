package v1

import (
	"database/sql"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/valyala/fasthttp"
	"golang.org/x/exp/slog"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/limits"
	"github.com/osuAkatsuki/akatsuki-api/common/passwords"
)

const (
	// sessionCookie has the API token that the website's visitor is logged in with.
	sessionCookie = "rt"
	// identityCookie stays after logging out, and tells which account a browser belongs to.
	identityCookie = "y"

	sessionLifetime  = 30 * 24 * time.Hour
	identityLifetime = 6 * 30 * 24 * time.Hour
)

type sessionUser struct {
	ID                    int               `json:"id"`
	Username              string            `json:"username"`
	Country               string            `json:"country"`
	AvatarURLs            common.AvatarURLs `json:"avatar_urls"`
	Privileges            uint64            `json:"privileges"`
	FavouriteMode         int               `json:"favourite_mode"`
	ClanID                int               `json:"clan_id"`
	OwnsClan              bool              `json:"owns_clan"`
	MayHaveUserpage       bool              `json:"may_have_userpage"`
	HasFreeUsernameChange bool              `json:"has_free_username_change"`
}

type sessionResponse struct {
	common.ResponseBase
	// User is null for visitors who aren't logged in.
	User *sessionUser `json:"user"`
}

// SessionGET tells who is logged in. It also counts as activity on the website.
func SessionGET(md common.MethodData) common.CodeMessager {
	r := sessionResponse{ResponseBase: common.ResponseBase{Code: 200}}
	if !md.User.IsSession {
		return r
	}
	user := sessionUser{ID: md.ID()}
	err := md.DB.QueryRow(`
		SELECT username, country, avatar_upload_id, privileges, favourite_mode, clan_id, userpage_allowed,
		       has_free_username_change, EXISTS (SELECT 1 FROM clans WHERE owner = users.id)
		FROM users
		WHERE id = ?`, md.ID()).Scan(
		&user.Username, &user.Country, &user.AvatarURLs, &user.Privileges, &user.FavouriteMode, &user.ClanID,
		&user.MayHaveUserpage, &user.HasFreeUsernameChange, &user.OwnsClan)
	if err != nil {
		md.Err(err)
		return Err500
	}
	now := time.Now().Unix()
	if _, err := md.DB.Exec("UPDATE users SET latest_activity = ? WHERE id = ? AND latest_activity < ?", now, md.ID(), now-60); err != nil {
		md.Err(err)
	}
	r.User = &user
	return r
}

type loginRequest struct {
	// Username can also be an email address.
	Username string `json:"username"`
	Password string `json:"password"`
	Captcha  string `json:"captcha"`
}

// notVerifiedRefusal has what the website needs to notice when the account gets verified.
type notVerifiedRefusal struct {
	common.Refusal
	UserID int `json:"user_id"`
}

// SessionPOST logs somebody in.
func SessionPOST(md common.MethodData) common.CodeMessager {
	if md.ID() != 0 {
		return common.Refuse(409, "already_logged_in", "You're already logged in.")
	}
	var request loginRequest
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	if request.Username == "" || request.Password == "" {
		return common.Refuse(422, "incomplete", "Username or password not set.")
	}

	isEmail := strings.Contains(request.Username, "@")
	entered := common.SafeUsername(strings.TrimSpace(request.Username))
	if isEmail {
		entered = strings.ToLower(strings.TrimSpace(request.Username))
	}
	// Whoever has no account gets this hash, so that checking the password takes as long as with one.
	user := struct {
		ID         int
		Password   string
		Country    string
		Privileges uint64
	}{Password: passwords.OfNobody}
	err := sql.ErrNoRows
	// The columns can't be compared with anything else than ASCII.
	if isASCII(entered) && isEmail {
		err = md.DB.QueryRow("SELECT id, password_md5, country, privileges FROM users WHERE email = ?", entered).
			Scan(&user.ID, &user.Password, &user.Country, &user.Privileges)
	} else if isASCII(entered) {
		err = md.DB.QueryRow("SELECT id, password_md5, country, privileges FROM users WHERE username_safe = ?", entered).
			Scan(&user.ID, &user.Password, &user.Country, &user.Privileges)
	}
	if err != nil && err != sql.ErrNoRows {
		md.Err(err)
		return Err500
	}

	// Without a key nobody can solve one, so the limit stays.
	captchaSolved := request.Captcha != "" && common.GetSettings().RECAPTCHA_SECRET_KEY != "" &&
		solvesCaptcha(md, request.Captcha)
	attempt, err := limits.BeginLogin(md.R, md.DB, md.ClientIP(), user.ID, entered, passwords.MD5(request.Password), captchaSolved)
	switch err {
	case nil:
	case limits.ErrCaptchaNeeded:
		slog.Warn("Refused a login after too many wrong passwords", "user_id", user.ID)
		return common.Refuse(429, "captcha_needed", "There were too many wrong passwords. Please solve the captcha to log in.")
	case limits.ErrTooManyWrongPasswords:
		slog.Warn("Refused a login after too many wrong passwords", "user_id", user.ID)
		return common.Refuse(429, "too_many_wrong_passwords", "There were too many wrong passwords. Please try again in an hour.")
	default:
		md.Err(err)
		return Err500
	}

	// The answer is the same in both cases, so that it doesn't reveal which accounts exist.
	if !passwords.Matches(user.Password, request.Password) || user.ID == 0 {
		slog.Warn("Somebody tried to log in with a wrong password", "user_id", user.ID, "address", md.ClientIP())
		return common.Refuse(401, "wrong_credentials", "Incorrect username or password.")
	}
	if err := attempt.Succeeded(); err != nil {
		md.Err(err)
	}

	privileges := common.UserPrivileges(user.Privileges)
	if privileges&common.UserPrivilegePendingVerification != 0 {
		rememberIdentity(md, user.ID)
		return notVerifiedRefusal{
			common.Refusal{
				ResponseBase: common.ResponseBase{Code: 403, Message: "You will need to verify your account first."},
				Reason:       "not_verified",
			},
			user.ID,
		}
	}
	if privileges&common.UserPrivilegeNormal == 0 {
		return common.Refuse(403, "banned_or_locked", "You are not allowed to login. This means your account is either banned or locked.")
	}

	token, err := logInWith(md, user.ID, user.Password, request.Password)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if token == "" {
		return common.Refuse(401, "wrong_credentials", "Incorrect username or password.")
	}
	setCookie(md, sessionCookie, token, sessionLifetime)
	rememberIdentity(md, user.ID)
	if user.Country == unknownCountry {
		if err := saveCountry(md, user.ID); err != nil {
			md.Err(err)
		}
	}
	if err := logAddress(md, user.ID); err != nil {
		md.Err(err)
	}
	return common.SimpleResponse(200, "Logged in.")
}

// logInWith returns a new session's token, or nothing if the password isn't the one anymore that was checked.
// Otherwise somebody who knows the old password could log in while its owner changes it.
func logInWith(md common.MethodData, userID int, checkedHash string, password string) (token string, err error) {
	err = inTransaction(md, func(tx *sql.Tx) error {
		if unchanged, err := lockPassword(tx, userID, checkedHash); err != nil || !unchanged {
			return err
		}
		if passwords.NeedsRehash(checkedHash) {
			if err := savePassword(tx, userID, password); err != nil {
				return err
			}
		}
		token, err = createSession(md, tx, userID)
		return err
	})
	return token, err
}

// SessionDeletePOST logs somebody out.
func SessionDeletePOST(md common.MethodData) common.CodeMessager {
	if md.User.IsSession {
		if _, err := md.DB.Exec("DELETE FROM tokens WHERE id = ?", md.User.ID); err != nil {
			md.Err(err)
			return Err500
		}
	}
	setCookie(md, sessionCookie, "", 0)
	return common.SimpleResponse(200, "Logged out.")
}

// executor is a database, or a transaction in it.
type executor interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
}

// createSession returns the token for the cookie. Only set it once the transaction is done.
func createSession(md common.MethodData, tx executor, userID int) (string, error) {
	token := common.RandomString(32)
	_, err := tx.Exec(`
		INSERT INTO tokens (user, privileges, description, token, private, last_updated)
		VALUES (?, '0', ?, ?, '1', UNIX_TIMESTAMP())`,
		userID, md.ClientIP(), passwords.MD5(token))
	return token, err
}

// rememberIdentity only logs failures, because everything else works without it.
func rememberIdentity(md common.MethodData, userID int) {
	// Every account has one token, also if two browsers log in at the same time.
	_, err := md.DB.Exec("INSERT INTO identity_tokens (userid, token) VALUES (?, ?) ON DUPLICATE KEY UPDATE token = token",
		userID, common.RandomString(64))
	var token string
	if err == nil {
		err = md.DB.Get(&token, "SELECT token FROM identity_tokens WHERE userid = ?", userID)
	}
	if err != nil {
		md.Err(err)
		return
	}
	setCookie(md, identityCookie, token, identityLifetime)
}

func isASCII(s string) bool {
	for _, character := range s {
		if character > unicode.MaxASCII {
			return false
		}
	}
	return true
}

// setCookie deletes the cookie if its lifetime is 0.
func setCookie(md common.MethodData, name string, value string, lifetime time.Duration) {
	cookie := fasthttp.AcquireCookie()
	defer fasthttp.ReleaseCookie(cookie)
	cookie.SetKey(name)
	cookie.SetValue(value)
	cookie.SetPath("/")
	cookie.SetHTTPOnly(true)
	cookie.SetSecure(strings.HasPrefix(common.GetSettings().WEBSITE_URL, "https://"))
	cookie.SetSameSite(fasthttp.CookieSameSiteLaxMode)
	cookie.SetExpire(time.Now().Add(lifetime))
	if lifetime == 0 {
		cookie.SetExpire(fasthttp.CookieExpireDelete)
	}
	md.Ctx.Response.Header.SetCookie(cookie)
}

var outsideServices = http.Client{Timeout: 10 * time.Second}
