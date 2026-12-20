package v1

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/exp/slog"
	"gopkg.in/redis.v5"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/dataexport"
	"github.com/osuAkatsuki/akatsuki-api/common/limits"
	"github.com/osuAkatsuki/akatsuki-api/common/mail"
)

const (
	dataExportsPerDay = 3
	// Cloudflare gives up on a page after 100 seconds.
	dataExportTimeout = 80 * time.Second
)

// Only one export is made at a time, so that they can't slow down the database.
var dataExportSlot = make(chan struct{}, 1)

var errTooManyExports = common.Refuse(429, "too_many_exports", "You can only download your data a few times a day. Please try again tomorrow.")

// UsersSelfDataPOST sends a player a zip file with what we store about them.
func UsersSelfDataPOST(md common.MethodData) common.CodeMessager {
	var request struct {
		CurrentPassword string `json:"current_password"`
	}
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	if _, refusal := checkOwnPassword(md, request.CurrentPassword); refusal != nil {
		return refusal
	}

	select {
	case dataExportSlot <- struct{}{}:
		defer func() { <-dataExportSlot }()
	default:
		return common.Refuse(503, "busy", "We're busy preparing somebody else's data. Please try again in a minute.")
	}
	exportsKey := fmt.Sprintf("hanayo:data_exports:%d", md.ID())
	exports, err := md.R.Get(exportsKey).Int64()
	if err != nil && err != redis.Nil {
		md.Err(err)
		return Err500
	}
	if exports >= dataExportsPerDay {
		return errTooManyExports
	}
	archive, size, err := createDataExport(md)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if refusal := announceDataExport(md, exportsKey); refusal != nil {
		archive.Close()
		return refusal
	}
	slog.Info("A user exported their data", "user_id", md.ID())
	return common.File{
		ResponseBase: common.ResponseBase{Code: 200},
		Name:         fmt.Sprintf("akatsuki-data-%d.zip", md.ID()),
		ContentType:  "application/zip",
		Content:      archive,
		Size:         size,
	}
}

// announceDataExport counts the export and tells the owner, in case somebody else is using their account.
// The email has no data in it, because we don't verify that addresses are right.
func announceDataExport(md common.MethodData, exportsKey string) common.CodeMessager {
	if _, err := limits.Count(md.R, exportsKey, 24*time.Hour); err != nil {
		md.Err(err)
		return Err500
	}
	notice, err := mail.Reserve(md.R, mail.DataExported, md.ID())
	if err == mail.ErrTooMany {
		return errTooManyExports
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	var user struct {
		Username string
		Email    string
	}
	if err := md.DB.Get(&user, "SELECT username, email FROM users WHERE id = ?", md.ID()); err != nil {
		md.Err(err)
		return Err500
	}
	notice.SendInBackground(user.Email, user.Username, common.GetSettings().WEBSITE_URL+"/pwreset", language(md))
	return nil
}

// createDataExport returns a file that is gone from the disk once it's closed, and its size.
func createDataExport(md common.MethodData) (*os.File, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), dataExportTimeout)
	defer cancel()

	archive, err := os.CreateTemp("", "data-export-*.zip")
	if err != nil {
		return nil, 0, err
	}
	err = os.Remove(archive.Name())
	if err == nil {
		err = dataexport.Write(ctx, md.DB, archive, md.ID())
	}
	var size int64
	if err == nil {
		size, err = archive.Seek(0, io.SeekEnd)
	}
	if err == nil {
		_, err = archive.Seek(0, io.SeekStart)
	}
	if err != nil {
		archive.Close()
		return nil, 0, err
	}
	return archive, int(size), nil
}
