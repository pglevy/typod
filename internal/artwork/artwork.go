// Package artwork turns podcast artwork into small square WebP thumbnails.
package artwork

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/gen2brain/vpx/webp" // also registers WebP for image.Decode
	"golang.org/x/image/draw"
)

// maxPixels guards against files that decode to far more memory than their size
// suggests. Apple's largest podcast artwork is 3000x3000.
const maxPixels = 6000 * 6000

// Thumbnail scales the middle square of an image to size x size pixels.
func Thumbnail(data []byte, size int) ([]byte, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > maxPixels/config.Height {
		return nil, fmt.Errorf("unsupported image size %dx%d", config.Width, config.Height)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	corner := b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	square := image.Rectangle{Min: corner, Max: corner.Add(image.Pt(side, side))}

	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, square, draw.Src, nil)

	var out bytes.Buffer
	if err := webp.Encode(&out, dst, webp.EncodeOptions{Quality: 80, Method: webp.DefaultMethod}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
