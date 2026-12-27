package v1

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/valyala/fasthttp"

	"github.com/osuAkatsuki/akatsuki-api/common"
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
		if got, err := countGIFFrames(animation(t, frames, 40)); got != frames || err != nil {
			t.Errorf("counted %d frames (%v), want %d", got, err, frames)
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

	if _, err := imageFormat(animation(t, maxAnimationFrames+1, 1)); err != errDimensions {
		t.Errorf("got %v for too many tiny frames, want %v", err, errDimensions)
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

// Whatever the decoder accepts must have been counted right, also in files that somebody made to cheat.
func TestNoFrameIsMissed(t *testing.T) {
	whole := animation(t, 3, 8)
	for position := range whole {
		for _, value := range []byte{0x00, 0x01, 0x21, 0x2c, 0x3b, 0xf9, 0xfe, 0xff} {
			changed := bytes.Clone(whole)
			changed[position] = value
			decoded, err := gif.DecodeAll(bytes.NewReader(changed))
			if err != nil {
				continue
			}
			if got, err := countGIFFrames(changed); got < len(decoded.Image) && err == nil {
				t.Errorf("byte %d as %#x: counted %d frames, but there are %d", position, value, got, len(decoded.Image))
			}
		}
	}
	for length := range whole {
		if _, err := countGIFFrames(whole[:length]); err == nil {
			t.Errorf("a file that ends after %d bytes was accepted", length)
		}
	}
}

func uploading(content []byte) common.MethodData {
	var ctx fasthttp.RequestCtx
	ctx.Request.SetBody(content)
	return common.MethodData{Ctx: &ctx}
}

func TestUploadsAreShrunkIntoAPNG(t *testing.T) {
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 1000, 500)), nil); err != nil {
		t.Fatal(err)
	}
	saved, refusal := uploadedPNGWithin(uploading(photo.Bytes()), 256)
	if refusal != nil {
		t.Fatalf("a usual JPEG was refused: %v", refusal)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(saved))
	if err != nil || format != "png" || config.Width != 256 || config.Height != 128 {
		t.Errorf("got a %s of %dx%d (%v), want a png of 256x128", format, config.Width, config.Height, err)
	}
}

func TestUploadsThatArentImagesAreRefused(t *testing.T) {
	if _, refusal := uploadedPNGWithin(uploading([]byte("<svg></svg>")), 256); refusal != errNotAnImage {
		t.Errorf("got %v for an SVG, want %v", refusal, errNotAnImage)
	}
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, maxImageSide+1, 1))); err != nil {
		t.Fatal(err)
	}
	if _, refusal := uploadedPNGWithin(uploading(huge.Bytes()), 256); refusal != errImageTooBig {
		t.Errorf("got %v for a huge image, want %v", refusal, errImageTooBig)
	}
}
