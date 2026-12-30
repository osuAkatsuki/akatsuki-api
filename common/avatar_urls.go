package common

import "fmt"

// defaultAvatarUploadID is the picture of players without an avatar, which was stored like any other upload.
const defaultAvatarUploadID = "bb4cdd98-360f-4470-806d-39b1c0286184"

// AvatarURLs is where a player's avatar is. In the database, it's users.avatar_upload_id. Another avatar has other
// addresses, so clients can keep the pictures forever.
type AvatarURLs struct {
	// Small is 136 pixels wide and high, for lists.
	Small string `json:"small"`
	// Large is 256 pixels wide and high.
	Large string `json:"large"`
}

// Scan makes the addresses from the ID of an upload, or from NULL for a player without an avatar.
func (a *AvatarURLs) Scan(src interface{}) error {
	var uploadID string
	switch src := src.(type) {
	case nil:
		uploadID = defaultAvatarUploadID
	case []byte:
		uploadID = string(src)
	case string:
		uploadID = src
	default:
		return fmt.Errorf("an avatar's upload ID can't be a %T", src)
	}
	folder := "https://media.akatsuki.gg/uploads/" + uploadID
	*a = AvatarURLs{Small: folder + "/136.webp", Large: folder + "/256.webp"}
	return nil
}
