package v1

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"testing"
)

func animation(t *testing.T, frames int, side int) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	var g gif.GIF
	for range frames {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, side, side), palette))
		g.Delay = append(g.Delay, 5)
	}
	var file bytes.Buffer
	if err := gif.EncodeAll(&file, &g); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

func TestGIFFramesAreCounted(t *testing.T) {
	for _, frames := range []int{1, 2, 25} {
		if got := countGIFFrames(animation(t, frames, 40)); got != frames {
			t.Errorf("counted %d frames, want %d", got, frames)
		}
	}
}

func TestSmallFilesThatNeedMuchMemoryAreRefused(t *testing.T) {
	if _, err := imageFormat(animation(t, 20, 1000)); err != nil {
		t.Errorf("a usual animation was refused: %v", err)
	}
	if _, err := imageFormat(animation(t, 60, 3000)); err != errDimensions {
		t.Errorf("got %v for a huge animation, want %v", err, errDimensions)
	}

	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 20, 20)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := imageFormat(photo.Bytes()); err != nil {
		t.Errorf("a usual JPEG was refused: %v", err)
	}
	manyScans := append(photo.Bytes(), bytes.Repeat([]byte{0xff, 0xda}, maxJPEGScans)...)
	if _, err := imageFormat(manyScans); err != errDimensions {
		t.Errorf("got %v for a JPEG with too many scans, want %v", err, errDimensions)
	}
}

func TestBrokenGIFsDontCrash(t *testing.T) {
	whole := animation(t, 3, 40)
	for length := range whole {
		countGIFFrames(whole[:length])
	}
}
