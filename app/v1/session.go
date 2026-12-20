package v1

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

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
	ID                    int    `json:"id"`
	Username              string `json:"username"`
	Country               string `json:"country"`
	Privileges            uint64 `json:"privileges"`
	FavouriteMode         int    `json:"favourite_mode"`
	ClanID                int    `json:"clan_id"`
	OwnsClan              bool   `json:"owns_clan"`
	MayHaveUserpage       bool   `json:"may_have_userpage"`
	HasFreeUsernameChange bool   `json:"has_free_username_change"`
}

type sessionResponse struct {
	common.ResponseBase
	// User is null for visitors who aren't logged in.
	User *sessionUser `json:"user"`
}

// SessionGET tells who is logged in. It also counts as activity on the website.
func SessionGET(md common.MethodData) common.CodeMessager {
	r := sessionResponse{ResponseBase: common.ResponseBase{Code: 200}}
	if md.ID() == 0 {
		return r
	}
	user := sessionUser{ID: md.ID()}
	err := md.DB.QueryRow(`
		SELECT username, country, privileges, favourite_mode, clan_id, userpage_allowed,
		       has_free_username_change, EXISTS (SELECT 1 FROM clans WHERE owner = users.id)
		FROM users
		WHERE id = ?`, md.ID()).Scan(
		&user.Username, &user.Country, &user.Privileges, &user.FavouriteMode, &user.ClanID,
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

	column, entered := "username_safe", common.SafeUsername(strings.TrimSpace(request.Username))
	if strings.Contains(request.Username, "@") {
		column, entered = "email", strings.ToLower(strings.TrimSpace(request.Username))
	}
	var user struct {
		ID         int
		Password   string
		Country    string
		Privileges uint64
	}
	err := md.DB.QueryRow("SELECT id, password_md5, country, privileges FROM users WHERE "+column+" = ?", entered).
		Scan(&user.ID, &user.Password, &user.Country, &user.Privileges)
	if err != nil && err != sql.ErrNoRows {
		md.Err(err)
		return Err500
	}
	accountExists := err == nil

	captchaSolved := request.Captcha != "" && solvesCaptcha(md, request.Captcha)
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
	if !accountExists || !passwords.Matches(user.Password, request.Password) {
		return common.Refuse(401, "wrong_credentials", "Incorrect username or password.")
	}
	if err := attempt.Succeeded(); err != nil {
		md.Err(err)
	}
	if passwords.NeedsRehash(user.Password) {
		if err := savePassword(md.DB, user.ID, request.Password); err != nil {
			md.Err(err)
		}
	}

	privileges := common.UserPrivileges(user.Privileges)
	if privileges&common.UserPrivilegePendingVerification != 0 {
		if err := rememberIdentity(md, user.ID); err != nil {
			md.Err(err)
			return Err500
		}
		return common.Refuse(403, "not_verified", "You will need to verify your account first.")
	}
	if privileges&common.UserPrivilegeNormal == 0 {
		return common.Refuse(403, "banned_or_locked", "You are not allowed to login. This means your account is either banned or locked.")
	}

	if err := rememberIdentity(md, user.ID); err != nil {
		md.Err(err)
		return Err500
	}
	if err := startSession(md, md.DB, user.ID); err != nil {
		md.Err(err)
		return Err500
	}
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

// SessionDeletePOST logs somebody out.
func SessionDeletePOST(md common.MethodData) common.CodeMessager {
	if md.ID() != 0 {
		if _, err := md.DB.Exec("DELETE FROM tokens WHERE id = ? AND private = 1", md.User.ID); err != nil {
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

func startSession(md common.MethodData, db executor, userID int) error {
	token := common.RandomString(32)
	_, err := db.Exec(`
		INSERT INTO tokens (user, privileges, description, token, private, last_updated)
		VALUES (?, '0', ?, ?, '1', UNIX_TIMESTAMP())`,
		userID, md.ClientIP(), passwords.MD5(token))
	if err != nil {
		return err
	}
	setCookie(md, sessionCookie, token, sessionLifetime)
	return nil
}

func rememberIdentity(md common.MethodData, userID int) error {
	var token string
	err := md.DB.QueryRow("SELECT token FROM identity_tokens WHERE userid = ? LIMIT 1", userID).Scan(&token)
	if err == sql.ErrNoRows {
		token = common.RandomString(64)
		_, err = md.DB.Exec("INSERT INTO identity_tokens (userid, token) VALUES (?, ?)", userID, token)
	}
	if err != nil {
		return err
	}
	setCookie(md, identityCookie, token, identityLifetime)
	return nil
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
