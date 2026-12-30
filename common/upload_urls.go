package common

import "fmt"

// defaultAvatarUploadID is the picture of players without an avatar, which was stored like any other upload.
const defaultAvatarUploadID = "e93eef43-568c-4f83-87e4-7e44845a6a4f"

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
	if src == nil {
		src = defaultAvatarUploadID
	}
	folder, err := uploadFolder(src)
	*a = AvatarURLs{Small: folder + "/136.webp", Large: folder + "/256.webp"}
	return err
}

// BackgroundURLs is where the background of a profile or a clan is. In the database, it's the ID of an upload. NULL is no
// background, so scan it into a pointer.
type BackgroundURLs struct {
	// Small is at most 1200 pixels wide.
	Small string `json:"small"`
	// Large is at most 2400 pixels wide, for sharp screens.
	Large string `json:"large"`
}

// Scan makes the addresses from the ID of an upload.
func (b *BackgroundURLs) Scan(src interface{}) error {
	folder, err := uploadFolder(src)
	*b = BackgroundURLs{Small: folder + "/1200.webp", Large: folder + "/2400.webp"}
	return err
}

// ClanIconURL is where a clan's icon is, which is 256 pixels wide and high. It's empty for a clan without one. In the
// database, it's clans.icon_upload_id.
type ClanIconURL string

// Scan makes the address from the ID of an upload, or from NULL.
func (i *ClanIconURL) Scan(src interface{}) error {
	if src == nil {
		*i = ""
		return nil
	}
	folder, err := uploadFolder(src)
	*i = ClanIconURL(folder + "/256.webp")
	return err
}

func uploadFolder(uploadID interface{}) (string, error) {
	const uploads = "https://media.akatsuki.gg/uploads/"
	switch uploadID := uploadID.(type) {
	case []byte:
		return uploads + string(uploadID), nil
	case string:
		return uploads + uploadID, nil
	default:
		return "", fmt.Errorf("an upload's ID can't be a %T", uploadID)
	}
}
