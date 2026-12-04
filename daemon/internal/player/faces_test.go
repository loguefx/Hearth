package player

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestFace(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 300)) // a portrait: red everywhere
	for y := 0; y < 300; y++ {
		for x := 0; x < 200; x++ {
			img.Set(x, y, color.RGBA{220, 40, 10, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	px, err := Face(buf.Bytes(), 64)
	if err != nil || len(px) != 64*64*4 {
		t.Fatal(err, len(px))
	}
	at := func(x, y int) []byte { o := (y*64 + x) * 4; return px[o : o+4] }
	if c := at(32, 32); c[0] != 10 || c[1] != 40 || c[2] != 220 || c[3] != 255 {
		t.Fatalf("centre should be opaque red in BGRA: %v", c)
	}
	if c := at(0, 0); c[3] != 0 {
		t.Fatalf("corner should be transparent: %v", c)
	}
	if _, err := Face([]byte("not an image"), 64); err == nil {
		t.Fatal("garbage decoded")
	}
}
