package v1

import (
	"regexp"
	"strings"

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

// profileBackground is what's behind a player's name: a colour or a picture.
type profileBackground struct {
	// Colour is one such as "#ff66aa", or empty.
	Colour string `json:"colour"`
	// URLs is null if it's a colour.
	URLs *common.BackgroundURLs `json:"urls"`

	// TODO: remove these three once the website doesn't require them anymore. Type is 2 for a colour, which is then the
	// value, and otherwise 0 for no background, as the website before that can't show pictures from the URLs.
	Type  int    `json:"type"`
	Value string `json:"value"`
	Time  int64  `json:"time"`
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
		return saveBackgroundColour(md, nil)
	}
	if md.User.UserPrivileges&common.UserPrivilegeDonor == 0 {
		return errNotSupporter
	}
	colour := strings.ToLower(request.Colour)
	if !colourRegex.MatchString(colour) {
		return errWrongColour
	}
	return saveBackgroundColour(md, &colour)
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

// saveBackgroundColour replaces the background of the player's profile with a colour, or with nothing if it's nil.
func saveBackgroundColour(md common.MethodData, colour *string) common.CodeMessager {
	_, err := md.DB.Exec(`
		UPDATE users
		SET profile_background_colour = ?, profile_background_upload_id = NULL
		WHERE id = ?`, colour, md.ID())
	if err != nil {
		md.Err(err)
		return Err500
	}
	return common.SimpleResponse(200, "Your profile background has been saved.")
}
