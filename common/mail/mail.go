// Package mail sends all of the website's emails, so that their number is limited.
package mail

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/exp/slog"
	"gopkg.in/redis.v5"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/limits"
)

// PasswordResetWindow is also how long the link in such an email works. So while a
// player gets no new emails, the last link they got still works.
const PasswordResetWindow = 30 * time.Minute

// Every email costs money, and people can enter somebody else's address. All players share this, so it's far above
// a busy day (12 password resets in the last 30 days at most), so that nobody can use it up for everybody. Reaching
// it is logged, and Grafana tells staff.
const dailyPerKind = 1000

const english = "en"

type Kind struct {
	name       string
	perAccount int64
	window     time.Duration
}

var (
	PasswordReset = Kind{"password_reset", 3, PasswordResetWindow}
	EmailChanged  = Kind{"email_changed", 3, 24 * time.Hour}
	DataExported  = Kind{"data_exported", 3, 24 * time.Hour}
)

var ErrTooMany = errors.New("too many emails were sent")

type text struct {
	Subject string `json:"subject"`
	// Body has a %s for the player's name, and one for a link.
	Body string `json:"body"`
}

//go:embed texts.json
var textsJSON []byte

// texts has the emails by language, and by the name of their kind.
var texts = func() map[string]map[string]text {
	var all map[string]map[string]text
	if err := json.Unmarshal(textsJSON, &all); err != nil {
		panic("texts.json is broken: " + err.Error())
	}
	return all
}()

// Permit allows sending one email.
type Permit struct {
	kind   Kind
	userID int
}

// Reserve returns ErrTooMany if a limit is reached. Ask for the permit before doing
// what the email is about: if the owner of an account couldn't be told about a
// change, it must not happen.
func Reserve(r *redis.Client, kind Kind, userID int) (Permit, error) {
	sent, err := limits.Count(r, fmt.Sprintf("hanayo:emails:%s:%d", kind.name, userID), kind.window)
	if err != nil {
		return Permit{}, err
	}
	if sent > kind.perAccount {
		return Permit{}, ErrTooMany
	}

	total, err := limits.Count(r, "hanayo:emails:"+kind.name+":total", 24*time.Hour)
	if err != nil {
		return Permit{}, err
	}
	if total > dailyPerKind {
		slog.Error("The daily limit for a kind of email is reached", "kind", kind.name, "limit", dailyPerKind)
		return Permit{}, ErrTooMany
	}
	return Permit{kind, userID}, nil
}

var client = http.Client{Timeout: 15 * time.Second}

// A variable, so that tests can receive the emails.
var apiURL = "https://api.mailgun.net/v3/"

// ErrOldDomain is returned for an address at akatsuki.pw, which isn't ours anymore.
var ErrOldDomain = errors.New("the address is at akatsuki.pw")

// Send writes to a player in English, and after that in the given language: whoever made the request may
// not be the owner of the account, and the owner has to understand it.
func (p Permit) Send(address string, username string, link string, language string) error {
	if common.IsAtOldDomain(address) {
		return ErrOldDomain
	}
	subject, body := compose(p.kind, username, link, language)
	settings := common.GetSettings()
	form := url.Values{
		"from":    {"Akatsuki <" + settings.MAILGUN_FROM + ">"},
		"to":      {address},
		"subject": {subject},
		"html":    {body},
	}
	request, err := http.NewRequest("POST", apiURL+settings.MAILGUN_DOMAIN+"/messages", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetBasicAuth("api", settings.MAILGUN_API_KEY)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("mailgun answered with status %d", response.StatusCode)
	}
	return nil
}

func compose(kind Kind, username string, link string, language string) (subject string, body string) {
	original := texts[english][kind.name]
	subject, body = original.Subject, fmt.Sprintf(original.Body, username, link)
	if translation, ok := texts[language][kind.name]; ok && language != english {
		subject += " / " + translation.Subject
		body += "<hr/>" + fmt.Sprintf(translation.Body, username, link)
	}
	return subject, body
}

// SendInBackground doesn't wait for the email. If sending fails, it's only logged.
func (p Permit) SendInBackground(address string, username string, link string, language string) {
	go func() {
		if err := p.Send(address, username, link, language); err != nil {
			slog.Error("Failed to send an email", "kind", p.kind.name, "user_id", p.userID, "error", err.Error())
		}
	}()
}
