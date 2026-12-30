package common

import "testing"

func TestAvatarURLsOfAnUpload(t *testing.T) {
	const uploadID = "29ae5ffe-10ee-4d37-91d8-071d1d18bd71"
	want := AvatarURLs{
		Small: "https://media.akatsuki.gg/uploads/" + uploadID + "/136.webp",
		Large: "https://media.akatsuki.gg/uploads/" + uploadID + "/256.webp",
	}
	for _, column := range []interface{}{uploadID, []byte(uploadID)} {
		var avatar AvatarURLs
		if err := avatar.Scan(column); err != nil || avatar != want {
			t.Errorf("Scan(%T) = %v, %v, want %v", column, avatar, err, want)
		}
	}
}

func TestPlayersWithoutAnAvatarShareOne(t *testing.T) {
	var avatar, sameAsUpload AvatarURLs
	if err := avatar.Scan(nil); err != nil {
		t.Fatal(err)
	}
	if err := sameAsUpload.Scan(defaultAvatarUploadID); err != nil {
		t.Fatal(err)
	}
	if avatar != sameAsUpload {
		t.Errorf("got %v, want %v", avatar, sameAsUpload)
	}
}
