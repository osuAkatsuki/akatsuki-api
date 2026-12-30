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

func TestClansWithoutAnIconHaveNoAddress(t *testing.T) {
	icon := ClanIconURL("of another clan")
	if err := icon.Scan(nil); err != nil || icon != "" {
		t.Errorf("got %q, %v", icon, err)
	}
	if err := icon.Scan([]byte("an-id")); err != nil || icon != "https://media.akatsuki.gg/uploads/an-id/256.webp" {
		t.Errorf("got %q, %v", icon, err)
	}
}

func TestBackgroundsHaveTwoWidths(t *testing.T) {
	var background BackgroundURLs
	want := BackgroundURLs{
		Small: "https://media.akatsuki.gg/uploads/an-id/1200.webp",
		Large: "https://media.akatsuki.gg/uploads/an-id/2400.webp",
	}
	if err := background.Scan([]byte("an-id")); err != nil || background != want {
		t.Errorf("got %v, %v, want %v", background, err, want)
	}
	if err := background.Scan(nil); err == nil {
		t.Error("NULL has to be scanned into a pointer")
	}
}
