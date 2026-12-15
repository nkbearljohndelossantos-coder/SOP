package signature_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"nkb-sop-system/internal/signature"
)

func TestBlackUploadedSignatureAutoConvertsToBlueInk(t *testing.T) {
	dir := t.TempDir()

	// Create white paper image with black signature stroke
	img := image.NewNRGBA(image.Rect(0, 0, 200, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 200; x++ {
			img.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
		}
	}
	for x := 30; x < 170; x++ {
		for dy := -2; dy <= 2; dy++ {
			img.SetNRGBA(x, 40+dy, color.NRGBA{10, 10, 10, 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, img); err != nil {
		t.Fatal(err)
	}

	fn, err := signature.ProcessUploadedImage(bytes.NewReader(raw.Bytes()), dir, 1)
	if err != nil {
		t.Fatalf("ProcessUploadedImage failed: %v", err)
	}

	outBytes, err := os.ReadFile(filepath.Join(dir, fn))
	if err != nil {
		t.Fatal(err)
	}
	outImg, err := png.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatal(err)
	}

	// Verify corner is transparent and visible ink pixels are Royal Blue (B >> R)
	corner := color.NRGBAModel.Convert(outImg.At(0, 0)).(color.NRGBA)
	if corner.A != 0 {
		t.Fatalf("expected transparent paper corner, got alpha=%d", corner.A)
	}

	blueInkPixels := 0
	b := outImg.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(outImg.At(x, y)).(color.NRGBA)
			if c.A > 200 {
				if c.B < 140 || c.B <= c.R*3 {
					t.Fatalf("expected Royal Blue ink pixel, got RGBA(%d,%d,%d,%d)", c.R, c.G, c.B, c.A)
				}
				blueInkPixels++
			}
		}
	}
	if blueInkPixels < 50 {
		t.Fatalf("expected visible blue ink pixels, got %d", blueInkPixels)
	}
}

func TestBlackCanvasSignatureAutoConvertsToBlueInk(t *testing.T) {
	dir := t.TempDir()
	img := image.NewNRGBA(image.Rect(0, 0, 160, 60))
	for x := 20; x < 140; x++ {
		for dy := -2; dy <= 2; dy++ {
			img.SetNRGBA(x, 30+dy, color.NRGBA{0, 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())

	fn, err := signature.ProcessCanvasDataURL(dataURL, dir, 2)
	if err != nil {
		t.Fatalf("ProcessCanvasDataURL failed: %v", err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, fn))
	outImg, _ := png.Decode(bytes.NewReader(raw))
	b := outImg.Bounds()
	foundBlue := false
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(outImg.At(x, y)).(color.NRGBA)
			if c.A > 200 {
				if c.B < 140 || c.B <= c.R*3 {
					t.Fatalf("expected blue ink on canvas output, got RGBA(%d,%d,%d,%d)", c.R, c.G, c.B, c.A)
				}
				foundBlue = true
			}
		}
	}
	if !foundBlue {
		t.Fatalf("expected visible blue ink pixels from canvas")
	}
}
