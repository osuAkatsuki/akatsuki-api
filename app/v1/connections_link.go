package v1

import (
	"net/url"
	"time"

	"github.com/osuAkatsuki/akatsuki-api/common"
)

type connection struct {
	ID string `json:"id"`
	// Username is empty if we don't know it.
	Username string `json:"username"`
}

type connectionsResponse struct {
	common.ResponseBase
	// Each is null if no account is linked.
	Discord *connection `json:"discord"`
	Twitch  *connection `json:"twitch"`
	Osu     *connection `json:"osu"`
}

// UsersSelfConnectionsGET returns the accounts on other websites that the player has linked.
func UsersSelfConnectionsGET(md common.MethodData) common.CodeMessager {
	var discordID, twitchID, twitchName, osuID, osuName *string
	err := md.DB.QueryRow(`
		SELECT discord_account_id, twitch_account_id, twitch_username, official_osu_user_id, official_osu_username
		FROM users
		WHERE id = ?`, md.ID()).Scan(&discordID, &twitchID, &twitchName, &osuID, &osuName)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return connectionsResponse{
		ResponseBase: common.ResponseBase{Code: 200},
		Discord:      newConnection(discordID, nil),
		Twitch:       newConnection(twitchID, twitchName),
		Osu:          newConnection(osuID, osuName),
	}
}

func newConnection(id *string, username *string) *connection {
	if id == nil {
		return nil
	}
	c := connection{ID: *id}
	if username != nil {
		c.Username = *username
	}
	return &c
}

// How long somebody has to log in on the other website.
const oauthStateLifetime = 10 * time.Minute

// linkTo sends the player to another website, which sends them back to the callback.
func linkTo(md common.MethodData, provider string, authorizeURL string, parameters url.Values) common.CodeMessager {
	state, err := common.NewOAuthState(provider, md.ID(), common.GetSettings().HANAYO_KEY, time.Now().Add(oauthStateLifetime))
	if err != nil {
		md.Err(err)
		return Err500
	}
	parameters.Set("response_type", "code")
	parameters.Set("state", state)
	md.Ctx.Redirect(authorizeURL+"?"+parameters.Encode(), 302)
	return common.SimpleResponse(302, "")
}

func DiscordLinkGET(md common.MethodData) common.CodeMessager {
	settings := common.GetSettings()
	return linkTo(md, "discord", "https://discord.com/oauth2/authorize", url.Values{
		"client_id": {settings.DISCORD_CLIENT_ID}, "redirect_uri": {settings.DISCORD_REDIRECT_URI}, "scope": {"identify"},
	})
}

func TwitchLinkGET(md common.MethodData) common.CodeMessager {
	settings := common.GetSettings()
	return linkTo(md, "twitch", "https://id.twitch.tv/oauth2/authorize", url.Values{
		"client_id": {settings.TWITCH_CLIENT_ID}, "redirect_uri": {settings.TWITCH_REDIRECT_URI},
	})
}

func OfficialOsuLinkGET(md common.MethodData) common.CodeMessager {
	settings := common.GetSettings()
	return linkTo(md, "osu", "https://osu.ppy.sh/oauth/authorize", url.Values{
		"client_id": {settings.OSU_OAUTH_CLIENT_ID}, "redirect_uri": {settings.OSU_OAUTH_REDIRECT_URI}, "scope": {"public identify"},
	})
}
