package common

import (
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

func getEnv(key string) string {
	val, exists := os.LookupEnv(key)
	if !exists {
		panic("Missing environment variable: " + key)
	}
	return val
}

func strToInt(s string) int {
	val, _ := strconv.Atoi(s)
	return val
}

func strToBool(s string) bool {
	val, _ := strconv.ParseBool(s)
	return val
}

type Settings struct {
	APP_PORT   int
	APP_DOMAIN string

	HANAYO_KEY string

	OSU_API_KEY string

	DB_SCHEME string
	DB_HOST   string
	DB_PORT   int
	DB_USER   string
	DB_PASS   string
	DB_NAME   string

	REDIS_HOST            string
	REDIS_PORT            int
	REDIS_PASS            string
	REDIS_DB              int
	REDIS_USE_SSL         bool
	REDIS_SSL_SERVER_NAME string

	DISCORD_CLIENT_ID     string
	DISCORD_CLIENT_SECRET string
	DISCORD_REDIRECT_URI  string

	TWITCH_CLIENT_ID     string
	TWITCH_CLIENT_SECRET string
	TWITCH_REDIRECT_URI  string

	OSU_OAUTH_CLIENT_ID     string
	OSU_OAUTH_CLIENT_SECRET string
	OSU_OAUTH_REDIRECT_URI  string

	// WEBSITE_URL is where people use the website, without a slash at the end.
	WEBSITE_URL string

	ASSETS_SERVICE_BASE_URL   string
	ASSETS_SERVICE_API_KEY    string
	BEATMAPS_SERVICE_BASE_URL string
	IP_LOOKUP_URL             string

	PAYPAL_EMAIL_ADDRESS string

	RECAPTCHA_SITE_KEY   string
	RECAPTCHA_SECRET_KEY string

	MAILGUN_DOMAIN  string
	MAILGUN_API_KEY string
	MAILGUN_FROM    string

	AWS_REGION            string
	AWS_ACCESS_KEY_ID     string
	AWS_SECRET_ACCESS_KEY string
	AWS_ENDPOINT_URL      string
	AWS_BUCKET_NAME       string
}

var settings = Settings{}

func LoadSettings() Settings {
	godotenv.Load()

	settings.APP_PORT = strToInt(getEnv("APP_PORT"))
	settings.APP_DOMAIN = getEnv("APP_DOMAIN")

	settings.HANAYO_KEY = getEnv("HANAYO_KEY")

	settings.OSU_API_KEY = getEnv("OSU_API_KEY")

	settings.DB_SCHEME = getEnv("DB_SCHEME")
	settings.DB_HOST = getEnv("DB_HOST")
	settings.DB_PORT = strToInt(getEnv("DB_PORT"))
	settings.DB_USER = getEnv("DB_USER")
	settings.DB_PASS = getEnv("DB_PASS")
	settings.DB_NAME = getEnv("DB_NAME")

	settings.REDIS_HOST = getEnv("REDIS_HOST")
	settings.REDIS_PORT = strToInt(getEnv("REDIS_PORT"))
	settings.REDIS_PASS = getEnv("REDIS_PASS")
	settings.REDIS_DB = strToInt(getEnv("REDIS_DB"))
	settings.REDIS_USE_SSL = strToBool(getEnv("REDIS_USE_SSL"))
	settings.REDIS_SSL_SERVER_NAME = getEnv("REDIS_SSL_SERVER_NAME")

	settings.DISCORD_CLIENT_ID = getEnv("DISCORD_CLIENT_ID")
	settings.DISCORD_CLIENT_SECRET = getEnv("DISCORD_CLIENT_SECRET")
	settings.DISCORD_REDIRECT_URI = getEnv("DISCORD_REDIRECT_URI")

	settings.TWITCH_CLIENT_ID = getEnv("TWITCH_CLIENT_ID")
	settings.TWITCH_CLIENT_SECRET = getEnv("TWITCH_CLIENT_SECRET")
	settings.TWITCH_REDIRECT_URI = getEnv("TWITCH_REDIRECT_URI")

	settings.OSU_OAUTH_CLIENT_ID = getEnv("OSU_OAUTH_CLIENT_ID")
	settings.OSU_OAUTH_CLIENT_SECRET = getEnv("OSU_OAUTH_CLIENT_SECRET")
	settings.OSU_OAUTH_REDIRECT_URI = getEnv("OSU_OAUTH_REDIRECT_URI")

	settings.WEBSITE_URL = getEnv("WEBSITE_URL")

	settings.ASSETS_SERVICE_BASE_URL = getEnv("ASSETS_SERVICE_BASE_URL")
	settings.ASSETS_SERVICE_API_KEY = getEnv("ASSETS_SERVICE_API_KEY")
	settings.BEATMAPS_SERVICE_BASE_URL = getEnv("BEATMAPS_SERVICE_BASE_URL")
	settings.IP_LOOKUP_URL = getEnv("IP_LOOKUP_URL")

	settings.PAYPAL_EMAIL_ADDRESS = getEnv("PAYPAL_EMAIL_ADDRESS")

	settings.RECAPTCHA_SITE_KEY = getEnv("RECAPTCHA_SITE_KEY")
	settings.RECAPTCHA_SECRET_KEY = getEnv("RECAPTCHA_SECRET_KEY")

	settings.MAILGUN_DOMAIN = getEnv("MAILGUN_DOMAIN")
	settings.MAILGUN_API_KEY = getEnv("MAILGUN_API_KEY")
	settings.MAILGUN_FROM = getEnv("MAILGUN_FROM")

	settings.AWS_REGION = getEnv("AWS_REGION")
	settings.AWS_ACCESS_KEY_ID = getEnv("AWS_ACCESS_KEY_ID")
	settings.AWS_SECRET_ACCESS_KEY = getEnv("AWS_SECRET_ACCESS_KEY")
	settings.AWS_ENDPOINT_URL = getEnv("AWS_ENDPOINT_URL")
	settings.AWS_BUCKET_NAME = getEnv("AWS_BUCKET_NAME")

	return settings
}

func GetSettings() Settings {
	return settings
}
