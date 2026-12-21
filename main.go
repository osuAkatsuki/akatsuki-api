package main

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/exp/slog"

	"github.com/osuAkatsuki/akatsuki-api/app"
	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/valyala/fasthttp"

	// Golint pls dont break balls
	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	"github.com/serenize/snaker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	slog.SetDefault(logger)

	slog.Info("Akatsuki API")

	settings := common.LoadSettings()

	dns := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&charset=utf8mb4,utf8&collation=utf8mb4_general_ci&interpolateParams=true",
		settings.DB_USER,
		settings.DB_PASS,
		settings.DB_HOST,
		settings.DB_PORT,
		settings.DB_NAME,
	)

	db, err := sqlx.Open(settings.DB_SCHEME, dns)
	if err != nil {
		slog.Error("Error opening DB connection", "error", err.Error())
	}
	configurePool(db)

	db.MapperFunc(func(s string) string {
		if x, ok := commonClusterfucks[s]; ok {
			return x
		}
		return snaker.CamelToSnake(s)
	})

	engine := app.Start(db)

	server := fasthttp.Server{
		Handler:        engine.Handler,
		HeaderReceived: app.RequestLimits,
		ErrorHandler:   app.HandleBadRequest,
	}
	err = server.ListenAndServe(fmt.Sprintf(":%d", settings.APP_PORT))
	if err != nil {
		slog.Error("Unable to start server", "error", err.Error())
	}
}

// The pool keeps idle connections for requests to reuse, instead of opening one for each. It closes those idle for an hour,
// well before MySQL's own limit of 8 hours. Open connections stay uncapped: some handlers query while they still read
// another query's rows, so under a cap, enough of them at once would each wait for a connection that none gives back.
func configurePool(db *sqlx.DB) {
	db.SetMaxIdleConns(16)
	db.SetConnMaxIdleTime(time.Hour)
}

var commonClusterfucks = map[string]string{
	"RegisteredOn": "register_datetime",
	"UsernameAKA":  "username_aka",
	"BeatmapMD5":   "beatmap_md5",
	"Count300":     "300_count",
	"Count100":     "100_count",
	"Count50":      "50_count",
	"CountGeki":    "gekis_count",
	"CountKatu":    "katus_count",
	"CountMiss":    "misses_count",
	"PP":           "pp",
}
