package v1

import (
	"regexp"
	"strings"
	"time"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/assets"
)

const MaxImageBytes = 10 << 20

var (
	errImageTooBig = common.Refuse(422, "image_too_big", "The image must be at most 4096 pixels on each side and 12 megapixels total.")
	errNotAnImage  = common.Refuse(422, "not_an_image", "Only PNG, JPEG, GIF and WebP images can be used.")
	errBusy        = common.Refuse(503, "busy", "There are many uploads at the moment. Please try again in a minute.")
)

// senderOf returns who sent an image, which assets-service keeps for reports of abuse.
func senderOf(md common.MethodData) assets.Sender {
	return assets.Sender{IPAddress: md.ClientIP(), UserAgent: string(md.Ctx.UserAgent())}
}

// refuseUpload answers with why assets-service didn't take an image.
func refuseUpload(md common.MethodData, err error) common.CodeMessager {
	switch err {
	case assets.ErrTooBig:
		return errImageTooBig
	case assets.ErrNotAPicture:
		return errNotAnImage
	case assets.ErrBusy:
		return errBusy
	case assets.ErrNoSuchClan:
		return errClanNotFound
	default:
		md.Err(err)
		return Err500
	}
}

// UsersSelfAvatarPOST makes the image in the body the player's avatar.
func UsersSelfAvatarPOST(md common.MethodData) common.CodeMessager {
	if err := assets.ChangeAvatar(md.ID(), md.Ctx.PostBody(), senderOf(md)); err != nil {
		return refuseUpload(md, err)
	}
	return common.SimpleResponse(200, "Your avatar was changed.")
}

// Types of backgrounds, as profile_backgrounds stores them.
const (
	backgroundNone = iota
	backgroundImage
	backgroundColour
	backgroundGIF
)

// profileBackground is what's behind a player's name.
type profileBackground struct {
	Type int `json:"type"`
	// Value is a colour such as "#ff66aa", if it's one.
	Value string `json:"value"`
	// URLs is null if it isn't a picture.
	URLs *common.BackgroundURLs `json:"urls" db:"upload_id"`
	// Time is when it was changed. TODO: remove it once the website doesn't require it anymore.
	Time int64 `json:"time"`
}

var colourRegex = regexp.MustCompile("^#([a-f0-9]{6}|[a-f0-9]{3})$")

var errWrongColour = common.Refuse(422, "wrong_colour", "The colour is invalid.")

var errNotSupporter = common.Refuse(403, "supporters_only", "Only supporters can do this.")

// UsersSelfBackgroundPOST sets the background of the player's profile to a colour, or removes it.
func UsersSelfBackgroundPOST(md common.MethodData) common.CodeMessager {
	var request struct {
		// Colour is empty to remove the background.
		Colour string `json:"colour"`
	}
	if md.Unmarshal(&request) != nil {
		return ErrBadJSON
	}
	if request.Colour == "" {
		return saveBackgroundColour(md, backgroundNone, "")
	}
	if md.User.UserPrivileges&common.UserPrivilegeDonor == 0 {
		return errNotSupporter
	}
	colour := strings.ToLower(request.Colour)
	if !colourRegex.MatchString(colour) {
		return errWrongColour
	}
	return saveBackgroundColour(md, backgroundColour, colour)
}

// UsersSelfBackgroundImagePOST saves the image in the body as the background of the player's profile.
func UsersSelfBackgroundImagePOST(md common.MethodData) common.CodeMessager {
	if md.User.UserPrivileges&common.UserPrivilegeDonor == 0 {
		return errNotSupporter
	}
	if err := assets.ChangeProfileBackground(md.ID(), md.Ctx.PostBody(), senderOf(md)); err != nil {
		return refuseUpload(md, err)
	}
	return common.SimpleResponse(200, "Your profile background has been saved.")
}

func saveBackgroundColour(md common.MethodData, kind int, colour string) common.CodeMessager {
	_, err := md.DB.Exec(`
		INSERT INTO profile_backgrounds (uid, time, type, value, upload_id)
		VALUES (?, ?, ?, ?, NULL) AS new
		ON DUPLICATE KEY UPDATE
			time = new.time, type = new.type, value = new.value, upload_id = new.upload_id`,
		md.ID(), time.Now().Unix(), kind, colour)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return common.SimpleResponse(200, "Your profile background has been saved.")
}
