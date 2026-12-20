package v1

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"regexp"
	"strings"
	"time"

	"golang.org/x/image/draw"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/osuAkatsuki/akatsuki-api/common/storage"
)

const (
	// MaxImageBytes is also the biggest request that the API accepts.
	MaxImageBytes  = 10 << 20
	maxImageSide   = 4096
	maxImagePixels = 12_000_000

	avatarSide = 256
)

var (
	errImageTooBig = common.Refuse(422, "image_too_big", "The image must be at most 4096 pixels on each side and 12 megapixels total.")
	errNotAnImage  = common.Refuse(422, "not_an_image", "Only PNG, JPEG and GIF images can be used.")
)

var errDimensions = errors.New("the image has too many pixels")

// imageFormat returns "png", "jpeg" or "gif". It checks the size before anything is decoded, because a
// small file can become a huge image.
func imageFormat(content []byte) (string, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return "", err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > maxImageSide || config.Height > maxImageSide ||
		config.Width*config.Height > maxImagePixels {
		return "", errDimensions
	}
	return format, nil
}

func refuseImage(err error) common.CodeMessager {
	if err == errDimensions {
		return errImageTooBig
	}
	return errNotAnImage
}

// shrink returns an image that fits into a square, with the same proportions.
func shrink(original image.Image, side int) image.Image {
	width, height := original.Bounds().Dx(), original.Bounds().Dy()
	if width <= side && height <= side {
		return original
	}
	newWidth, newHeight := side, max(1, height*side/width)
	if height > width {
		newWidth, newHeight = max(1, width*side/height), side
	}
	small := image.NewNRGBA(image.Rect(0, 0, newWidth, newHeight))
	draw.CatmullRom.Scale(small, small.Bounds(), original, original.Bounds(), draw.Src, nil)
	return small
}

// UsersSelfAvatarPOST saves the image in the body as the player's avatar.
func UsersSelfAvatarPOST(md common.MethodData) common.CodeMessager {
	content := md.Ctx.PostBody()
	if _, err := imageFormat(content); err != nil {
		return refuseImage(err)
	}
	uploaded, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return refuseImage(err)
	}
	var avatar bytes.Buffer
	if err := png.Encode(&avatar, shrink(uploaded, avatarSide)); err != nil {
		md.Err(err)
		return Err500
	}
	if err := storage.Put(fmt.Sprintf("avatars/%d.png", md.ID()), "image/png", avatar.Bytes()); err != nil {
		md.Err(err)
		return Err500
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
	// Value is the name of a file, or a colour such as "#ff66aa".
	Value string `json:"value"`
	// Time is when it was changed, to tell browsers to load it again.
	Time int64 `json:"time"`
}

var colourRegex = regexp.MustCompile("^#([a-f0-9]{6}|[a-f0-9]{3})$")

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
		return saveBackground(md, backgroundNone, "")
	}
	if md.User.UserPrivileges&common.UserPrivilegeDonor == 0 {
		return errNotSupporter
	}
	colour := strings.ToLower(request.Colour)
	if !colourRegex.MatchString(colour) {
		return common.Refuse(422, "wrong_colour", "The colour is invalid.")
	}
	return saveBackground(md, backgroundColour, colour)
}

// UsersSelfBackgroundImagePOST saves the image in the body as the background of the player's profile.
func UsersSelfBackgroundImagePOST(md common.MethodData) common.CodeMessager {
	if md.User.UserPrivileges&common.UserPrivilegeDonor == 0 {
		return errNotSupporter
	}
	content := md.Ctx.PostBody()
	format, err := imageFormat(content)
	if err != nil {
		return refuseImage(err)
	}
	// Images are always written anew, so that nothing else can hide in them.
	var background bytes.Buffer
	if format == "gif" && md.User.UserPrivileges&common.UserPrivilegePremium != 0 {
		animation, err := gif.DecodeAll(bytes.NewReader(content))
		if err != nil {
			return refuseImage(err)
		}
		if err := gif.EncodeAll(&background, animation); err != nil {
			md.Err(err)
			return Err500
		}
		return uploadBackground(md, backgroundGIF, "gif", "image/gif", background.Bytes())
	}
	uploaded, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return refuseImage(err)
	}
	if err := jpeg.Encode(&background, uploaded, &jpeg.Options{Quality: 88}); err != nil {
		md.Err(err)
		return Err500
	}
	return uploadBackground(md, backgroundImage, "jpg", "image/jpeg", background.Bytes())
}

func uploadBackground(md common.MethodData, kind int, extension string, contentType string, content []byte) common.CodeMessager {
	name := fmt.Sprintf("%d.%s", md.ID(), extension)
	if err := storage.Put("profile-backgrounds/"+name, contentType, content); err != nil {
		md.Err(err)
		return Err500
	}
	return saveBackground(md, kind, name)
}

func saveBackground(md common.MethodData, kind int, value string) common.CodeMessager {
	_, err := md.DB.Exec(`
		INSERT INTO profile_backgrounds (uid, time, type, value) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			time = GREATEST(VALUES(time), time + 1), type = VALUES(type), value = VALUES(value)`,
		md.ID(), time.Now().Unix(), kind, value)
	if err != nil {
		md.Err(err)
		return Err500
	}
	return common.SimpleResponse(200, "Your profile background has been saved.")
}
