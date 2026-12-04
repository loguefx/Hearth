package player

// Cast photos for the pause screen. mpv's on-screen layer draws text, not pictures, but its
// overlay-add command shows raw BGRA pixels from a file: Hearth turns each photo into a
// round face of that format.

import (
	"bytes"
	"image"
	_ "image/jpeg" // Jellyfin serves JPEG
	_ "image/png"
	"math"
	"os"
)

// Face crops a photo to a centred square, scales it to size×size and masks it round. The
// result is premultiplied BGRA (what overlay-add expects), size*size*4 bytes.
func Face(photo []byte, size int) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(photo))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	// Faces sit in the upper part of a portrait: crop from near the top, not the middle.
	x0 := b.Min.X + (b.Dx()-side)/2
	y0 := b.Min.Y + (b.Dy()-side)/5
	out := make([]byte, size*size*4)
	r := float64(size) / 2
	scale := float64(side) / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			// Edge softening: coverage of this pixel by the circle (1-pixel ramp).
			d := math.Hypot(float64(x)+0.5-r, float64(y)+0.5-r)
			cov := math.Max(0, math.Min(1, r-d+0.5))
			if cov == 0 {
				continue
			}
			// Box-average the source pixels this output pixel covers.
			var rs, gs, bs, n float64
			sx0, sy0 := x0+int(float64(x)*scale), y0+int(float64(y)*scale)
			sx1, sy1 := max(sx0+1, x0+int(float64(x+1)*scale)), max(sy0+1, y0+int(float64(y+1)*scale))
			for sy := sy0; sy < sy1 && sy < b.Max.Y; sy++ {
				for sx := sx0; sx < sx1 && sx < b.Max.X; sx++ {
					cr, cg, cb, _ := src.At(sx, sy).RGBA()
					rs, gs, bs, n = rs+float64(cr>>8), gs+float64(cg>>8), bs+float64(cb>>8), n+1
				}
			}
			if n == 0 {
				continue
			}
			o := (y*size + x) * 4
			out[o] = byte(bs / n * cov)
			out[o+1] = byte(gs / n * cov)
			out[o+2] = byte(rs / n * cov)
			out[o+3] = byte(255 * cov)
		}
	}
	return out, nil
}

// WriteFace saves Face's pixels for overlay-add.
func WriteFace(path string, photo []byte, size int) error {
	px, err := Face(photo, size)
	if err != nil {
		return err
	}
	return os.WriteFile(path, px, 0o600)
}
