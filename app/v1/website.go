package v1

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"gopkg.in/redis.v5"

	"github.com/jmoiron/sqlx"
	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/externals"
)

type websiteResponse struct {
	common.ResponseBase
	WebsiteMaintenance bool `json:"website_maintenance"`
	GameMaintenance    bool `json:"game_maintenance"`
	// Alert is shown on every page, and HomepageAlert on the homepage. Staff write them, in HTML.
	Alert            string `json:"alert"`
	HomepageAlert    string `json:"homepage_alert"`
	ClanCreationOpen bool   `json:"clan_creation_open"`
	PatcherAvailable bool   `json:"patcher_available"`
	// CaptchaSiteKey is for showing captchas. It's empty if there are none, as in development.
	CaptchaSiteKey string `json:"captcha_site_key"`
}

// WebsiteGET returns what staff can change about the website.
func WebsiteGET(md common.MethodData) common.CodeMessager {
	settings, err := systemSettings(md.DB, "website_maintenance", "game_maintenance", "website_global_alert",
		"website_home_alert", "ccreation_enabled", "patcher_download")
	if err != nil {
		md.Err(err)
		return Err500
	}
	return websiteResponse{
		ResponseBase:       common.ResponseBase{Code: 200},
		WebsiteMaintenance: settings["website_maintenance"].Int != 0,
		GameMaintenance:    settings["game_maintenance"].Int != 0,
		Alert:              externals.WellFormedHTML(settings["website_global_alert"].Text),
		HomepageAlert:      externals.WellFormedHTML(settings["website_home_alert"].Text),
		ClanCreationOpen:   settings["ccreation_enabled"].Int != 0,
		PatcherAvailable:   settings["patcher_download"].Int != 0,
		CaptchaSiteKey:     common.GetSettings().RECAPTCHA_SITE_KEY,
	}
}

type homepageResponse struct {
	common.ResponseBase
	// The numbers are null until new-cron has counted them.
	Players     *int64 `json:"players"`
	Scores      *int64 `json:"scores"`
	Beatmaps    *int64 `json:"beatmaps"`
	HoursPlayed *int64 `json:"hours_played"`
	// TrendingBeatmaps is what new-cron wrote to redis, as it is.
	TrendingBeatmaps json.RawMessage `json:"trending_beatmaps"`
}

// HomepageGET returns what the homepage shows, except for the activity in a mode.
func HomepageGET(md common.MethodData) common.CodeMessager {
	r := homepageResponse{ResponseBase: common.ResponseBase{Code: 200}}
	for key, number := range map[string]**int64{
		"akatsuki:registered_users":     &r.Players,
		"akatsuki:submitted_scores":     &r.Scores,
		"akatsuki:ranked_beatmaps":      &r.Beatmaps,
		"akatsuki:total_playtime_hours": &r.HoursPlayed,
	} {
		counted, err := md.R.Get(key).Int64()
		if err == nil {
			*number = &counted
		} else if err != redis.Nil {
			md.Err(err)
		}
	}
	r.TrendingBeatmaps = cachedList(md, "akatsuki:trending_beatmaps")
	return r
}

type playerCountriesResponse struct {
	common.ResponseBase
	Countries []string `json:"countries"`
}

// PlayerCountriesGET returns the countries of our players, those with the most first.
func PlayerCountriesGET(md common.MethodData) common.CodeMessager {
	countries, err := md.R.ZRevRange("hanayo:country_list", 0, -1).Result()
	if err != nil {
		md.Err(err)
		return Err500
	}
	return playerCountriesResponse{common.ResponseBase{Code: 200}, countries}
}

type homepageActivityResponse struct {
	common.ResponseBase
	FirstPlaces []homepagePlay `json:"first_places"`
	HighPP      []homepagePlay `json:"high_pp"`
}

// homepagePlay has the fields that the cron job stored, and the player's avatar as "avatar_urls".
type homepagePlay map[string]interface{}

// HomepageActivityGET returns the newest first places and the best recent plays of a mode.
func HomepageActivityGET(md common.MethodData) common.CodeMessager {
	mode, modeErr := strconv.Atoi(md.Query("mode"))
	relax, relaxErr := strconv.Atoi(md.Query("rx"))
	if modeErr != nil || relaxErr != nil || !isPlayable(mode, relax) {
		return common.Refuse(400, "wrong_mode", "There is no such combination of mode and rx.")
	}
	statsMode := mode + 4*relax
	r := homepageActivityResponse{ResponseBase: common.ResponseBase{Code: 200}}
	var err error
	r.FirstPlaces, err = homepagePlays(md, fmt.Sprintf("akatsuki:first_places:%d", statsMode))
	if err == nil {
		r.HighPP, err = homepagePlays(md, fmt.Sprintf("akatsuki:high_pp:%d", statsMode))
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	return r
}

func homepagePlays(md common.MethodData, key string) ([]homepagePlay, error) {
	plays := []homepagePlay{}
	// Numbers stay as they're written, as some score IDs are too big for a float64.
	decoder := json.NewDecoder(bytes.NewReader(cachedList(md, key)))
	decoder.UseNumber()
	if err := decoder.Decode(&plays); err != nil || len(plays) == 0 {
		return plays, err
	}
	userIDs := make([]interface{}, len(plays))
	for i, play := range plays {
		userIDs[i] = play["userid"]
	}
	query, params, err := sqlx.In("SELECT id, avatar_upload_id FROM users WHERE id IN (?)", userIDs)
	if err != nil {
		return nil, err
	}
	var players []struct {
		ID         string
		AvatarURLs common.AvatarURLs `db:"avatar_upload_id"`
	}
	if err := md.DB.Select(&players, query, params...); err != nil {
		return nil, err
	}
	avatars := make(map[string]common.AvatarURLs, len(players))
	for _, player := range players {
		avatars[player.ID] = player.AvatarURLs
	}
	shown := []homepagePlay{}
	for _, play := range plays {
		avatar, exists := avatars[fmt.Sprint(play["userid"])]
		if exists {
			play["avatar_urls"] = avatar
			shown = append(shown, play)
		}
	}
	return shown, nil
}

// isPlayable is true for all modes in vanilla, all but mania with relax, and only osu! with autopilot.
func isPlayable(mode int, relax int) bool {
	modes := map[int]int{0: 4, 1: 3, 2: 1}[relax]
	return mode >= 0 && mode < modes
}

// cachedList returns a JSON array from redis. It's empty if there is none.
func cachedList(md common.MethodData, key string) json.RawMessage {
	list, err := md.R.Get(key).Bytes()
	if err != nil && err != redis.Nil {
		md.Err(err)
	}
	if err != nil || !json.Valid(list) || list[0] != '[' {
		return json.RawMessage("[]")
	}
	return list
}

type userpagePreviewResponse struct {
	common.ResponseBase
	HTML string `json:"html"`
}

// UserpagePreviewPOST shows what a userpage will look like, without saving it.
func UserpagePreviewPOST(md common.MethodData) common.CodeMessager {
	var request struct {
		Text string `json:"text"`
	}
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	if len(request.Text) > maxUserpageBytes {
		return common.Refuse(422, "too_long", "Userpage content is too long, maximum is 65535 characters.")
	}
	return userpagePreviewResponse{common.ResponseBase{Code: 200}, externals.ConvertBBCodeToHTML(request.Text)}
}

const maxUserpageBytes = 65535
