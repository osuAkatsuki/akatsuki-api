package app

import (
	"crypto/tls"
	"fmt"
	"time"

	fhr "github.com/buaazp/fasthttprouter"
	"github.com/jmoiron/sqlx"
	"github.com/osuAkatsuki/akatsuki-api/app/internals"
	"github.com/osuAkatsuki/akatsuki-api/app/peppy"
	v1 "github.com/osuAkatsuki/akatsuki-api/app/v1"
	"github.com/osuAkatsuki/akatsuki-api/common"
	"gopkg.in/redis.v5"
)

var (
	db  *sqlx.DB
	red *redis.Client
)

// Start begins taking HTTP connections.
func Start(dbO *sqlx.DB) *fhr.Router {
	db = dbO

	rawRouter := fhr.New()
	r := router{rawRouter}

	settings := common.GetSettings()

	// initialise redis
	var tlsConfig *tls.Config
	if settings.REDIS_USE_SSL {
		tlsConfig = &tls.Config{
			ServerName: settings.REDIS_SSL_SERVER_NAME,
		}
	}
	red = redis.NewClient(&redis.Options{
		Addr:      fmt.Sprintf("%s:%d", settings.REDIS_HOST, settings.REDIS_PORT),
		Password:  settings.REDIS_PASS,
		DB:        settings.REDIS_DB,
		TLSConfig: tlsConfig,
	})
	peppy.R = red

	// token updater
	go tokenUpdater(db)

	// start load achievements
	go v1.LoadAchievementsEvery(db, time.Minute*10)

	// peppyapi
	{
		r.Peppy("/api/get_user", peppy.GetUser)
		r.Peppy("/api/get_match", peppy.GetMatch)
		r.Peppy("/api/get_user_recent", peppy.GetUserRecent)
		r.Peppy("/api/get_user_best", peppy.GetUserBest)
		r.Peppy("/api/get_scores", peppy.GetScores)
		r.Peppy("/api/get_beatmaps", peppy.GetBeatmap)
	}

	// v1 API
	{
		r.Method("/_health", v1.HealthGET)

		r.POSTMethod("/api/v1/tokens/self/delete", v1.TokenSelfDeletePOST)

		// What the website needs
		r.Method("/api/v1/website", v1.WebsiteGET)
		r.Method("/api/v1/homepage", v1.HomepageGET)
		r.Method("/api/v1/leaderboard/countries", v1.PlayerCountriesGET)
		r.Method("/api/v1/homepage/activity", v1.HomepageActivityGET)
		r.Method("/api/v1/beatmapset", v1.BeatmapsetGET)
		r.Method("/api/v1/beatmapsets/search", v1.BeatmapsetSearchGET)
		r.Method("/api/v1/beatmap_tags", v1.BeatmapTagsGET)

		// Accounts
		r.Method("/api/v1/session", v1.SessionGET)
		r.POSTMethod("/api/v1/session", v1.SessionPOST)
		r.POSTMethod("/api/v1/session/delete", v1.SessionDeletePOST)
		r.Method("/api/v1/registration", v1.RegistrationGET)
		r.POSTMethod("/api/v1/registration", v1.RegistrationPOST)
		r.Method("/api/v1/registration/verification", v1.RegistrationVerificationGET)
		r.Method("/api/v1/password-recovery", v1.PasswordRecoveryGET)
		r.POSTMethod("/api/v1/password-recovery", v1.PasswordRecoveryPOST)
		r.POSTMethod("/api/v1/password-recovery/finish", v1.PasswordRecoveryFinishPOST)

		// Auth-free API endpoints (public data)
		r.Method("/api/v1/ping", v1.PingGET)
		r.Method("/api/v1/surprise_me", v1.SurpriseMeGET)

		r.Method("/api/v1/match", v1.MatchGET)

		r.Method("/api/v1/users", v1.UsersGET)
		r.Method("/api/v1/users/whatid", v1.UserWhatsTheIDGET)
		r.Method("/api/v1/users/full", v1.UserFullGET)
		r.Method("/api/v1/users/achievements", v1.UserAchievementsGET)
		r.Method("/api/v1/users/dans", v1.UserDansGET)
		r.Method("/api/v1/users/userpage", v1.UserUserpageGET)
		r.Method("/api/v1/users/lookup", v1.UserLookupGET)
		r.Method("/api/v1/users/scores/best", v1.UserScoresBestGET)
		r.Method("/api/v1/users/scores/recent", v1.UserScoresRecentGET)
		r.Method("/api/v1/users/scores/first", v1.UserFirstGET)
		r.Method("/api/v1/users/scores/pinned", v1.UserScoresPinnedGET)
		r.Method("/api/v1/users/most_played", v1.UserMostPlayedBeatmapsGET)
		r.Method("/api/v1/users/beatmap_status_changes", v1.UserBeatmapStatusChangesGET)
		r.Method("/api/v1/users/home", v1.UserHomeGET)
		r.Method("/api/v1/badges", v1.BadgesGET)
		r.Method("/api/v1/badges/members", v1.BadgeMembersGET)
		r.Method("/api/v1/clans", v1.ClansGET)
		r.Method("/api/v1/clans/members", v1.ClanMembersGET)
		r.Method("/api/v1/clans/members/stats", v1.ClanMembersStatsGET)
		r.Method("/api/v1/clans/scores/best", v1.ClanScoresBestGET)
		r.Method("/api/v1/clans/stats", v1.ClanStatsGET)
		r.Method("/api/v1/clans/stats/all", v1.ClanLeaderboardGET)
		r.Method("/api/v1/clans/stats/first", v1.ClansFirstPlaceRankingGET)
		r.Method("/api/v1/clans/invite", v1.ResolveInviteGET)
		r.Method("/api/v1/tbadges", v1.TBadgesGET)
		r.Method("/api/v1/tbadges/members", v1.TBadgeMembersGET)
		r.Method("/api/v1/beatmaps", v1.BeatmapGET)
		r.Method("/api/v1/leaderboard", v1.LeaderboardGET)
		r.Method("/api/v1/leaderboard/mania", v1.ManiaKeyLeaderboardGET)
		r.Method("/api/v1/tokens", v1.TokenGET)
		r.Method("/api/v1/users/self", v1.UserSelfGET)
		r.Method("/api/v1/tokens/self", v1.TokenSelfGET)
		r.Method("/api/v1/blog/posts", v1.BlogPostsGET)
		r.Method("/api/v1/score", v1.ScoreGET)
		r.Method("/api/v1/scores", v1.ScoresGET)
		r.Method("/api/v1/scores/top", v1.TopPlaysGET)
		r.Method("/api/v1/grades", v1.UserGradesGET)
		r.Method("/api/v1/countries", v1.CountriesGET)
		r.Method("/api/v1/hypothetical-rank", v1.HypotheticalRankGET)

		r.Method("/api/v1/discord/callback", v1.DiscordCallbackGET, common.PrivilegeReadConfidential)
		r.Method("/api/v1/twitch/callback", v1.TwitchCallbackGET, common.PrivilegeReadConfidential)
		r.Method("/api/v1/osu/callback", v1.OfficialOsuCallbackGET, common.PrivilegeReadConfidential)

		// ReadConfidential privilege required
		r.Method("/api/v1/friends", v1.FriendsGET, common.PrivilegeReadConfidential)
		r.Method("/api/v1/followers", v1.FollowersGET, common.PrivilegeReadConfidential)
		r.Method("/api/v1/friends/with", v1.FriendsWithGET, common.PrivilegeReadConfidential)
		r.Method("/api/v1/users/self/donor_info", v1.UsersSelfDonorInfoGET, common.PrivilegeReadConfidential)
		r.Method("/api/v1/users/self/favourite_mode", v1.UsersSelfFavouriteModeGET, common.PrivilegeReadConfidential)
		r.Method("/api/v1/users/self/settings", v1.UsersSelfSettingsGET, common.PrivilegeReadConfidential)
		r.SessionMethod("/api/v1/users/self/connections", v1.UsersSelfConnectionsGET)
		r.SessionMethod("/api/v1/clans/self", v1.ClansSelfGET)

		// Write privilege required
		r.POSTMethod("/api/v1/friends/add", v1.FriendsAddPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/friends/del", v1.FriendsDelPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/users/scores/pin", v1.ScoresPinAddPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/users/scores/unpin", v1.ScoresPinDelPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/users/self/connections/unlink-discord", v1.DiscordUnlinkPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/users/self/connections/unlink-twitch", v1.TwitchUnlinkPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/users/self/connections/unlink-osu", v1.OfficialOsuUnlinkPOST, common.PrivilegeWrite)
		r.SessionMethod("/api/v1/discord/link", v1.DiscordLinkGET)
		r.SessionMethod("/api/v1/twitch/link", v1.TwitchLinkGET)
		r.SessionMethod("/api/v1/osu/link", v1.OfficialOsuLinkGET)
		r.POSTMethod("/api/v1/users/self/settings", v1.UsersSelfSettingsPOST, common.PrivilegeWrite)
		r.SessionPOSTMethod("/api/v1/users/self/credentials", v1.UsersSelfCredentialsPOST)
		r.SessionPOSTMethod("/api/v1/users/self/username", v1.UsersSelfUsernamePOST)
		r.SessionPOSTMethod("/api/v1/users/self/irc-token", v1.UsersSelfIRCTokenPOST)
		r.SessionPOSTMethod("/api/v1/users/self/data", v1.UsersSelfDataPOST)
		r.UploadMethod("/api/v1/users/self/avatar", v1.UsersSelfAvatarPOST)
		r.SessionPOSTMethod("/api/v1/users/self/background", v1.UsersSelfBackgroundPOST)
		r.UploadMethod("/api/v1/users/self/background/image", v1.UsersSelfBackgroundImagePOST)
		r.SessionPOSTMethod("/api/v1/userpage/preview", v1.UserpagePreviewPOST)
		r.SessionPOSTMethod("/api/v1/clans/create", v1.ClanCreatePOST)
		r.UploadMethod("/api/v1/clans/self/icon", v1.ClansSelfIconPOST)
		r.SessionPOSTMethod("/api/v1/clans/self/icon/delete", v1.ClansSelfIconDeletePOST)
		r.UploadMethod("/api/v1/clans/self/background", v1.ClansSelfBackgroundPOST)
		r.SessionPOSTMethod("/api/v1/clans/self/background/delete", v1.ClansSelfBackgroundDeletePOST)
		r.POSTMethod("/api/v1/users/self/userpage", v1.UserSelfUserpagePOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/clans/join", v1.ClanJoinPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/clans/invite", v1.ClanGenerateInvitePOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/clans/leave", v1.ClanLeavePOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/clans/settings", v1.ClanSettingsPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/clans/kick", v1.ClanKickPOST, common.PrivilegeWrite)
		r.POSTMethod("/api/v1/clans/transfer-ownership", v1.ClanTransferOwnershipPOST, common.PrivilegeWrite)
	}

	// in the new osu-web, the old endpoints are also in /v1 it seems. So /shrug
	{
		r.Peppy("/api/v1/get_user", peppy.GetUser)
		r.Peppy("/api/v1/get_match", peppy.GetMatch)
		r.Peppy("/api/v1/get_user_recent", peppy.GetUserRecent)
		r.Peppy("/api/v1/get_user_best", peppy.GetUserBest)
		r.Peppy("/api/v1/get_scores", peppy.GetScores)
		r.Peppy("/api/v1/get_beatmaps", peppy.GetBeatmap)
	}

	r.GET("/api/status", internals.Status)

	rawRouter.NotFound = v1.Handle404

	return rawRouter
}
