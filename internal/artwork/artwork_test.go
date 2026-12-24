package artwork

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestThumbnail(t *testing.T) {
	// A wide image that is red apart from a blue square in the middle, which is
	// the part that should be kept.
	src := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for y := range 100 {
		for x := range 300 {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 100 && x < 200 {
				c = color.RGBA{0, 0, 255, 255}
			}
			src.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}

	thumb, err := Thumbnail(buf.Bytes(), 48)
	if err != nil {
		t.Fatal(err)
	}
	got, format, err := image.Decode(bytes.NewReader(thumb))
	if err != nil {
		t.Fatal(err)
	}
	if format != "webp" || got.Bounds().Size() != image.Pt(48, 48) {
		t.Errorf("got a %s of size %v", format, got.Bounds().Size())
	}
	for _, p := range []image.Point{{4, 24}, {24, 24}, {43, 24}} {
		r, _, b, _ := got.At(p.X, p.Y).RGBA()
		if b < 0xc000 || r > 0x4000 {
			t.Errorf("pixel %v = %v, want blue", p, got.At(p.X, p.Y))
		}
	}
}

func TestThumbnailRejectsOtherFiles(t *testing.T) {
	if _, err := Thumbnail([]byte("<svg/>"), 48); err == nil {
		t.Error("want an error")
	}
}
