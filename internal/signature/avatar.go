package signature

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"
)

// ProcessAvatarImage decodes a PNG/JPEG profile photo, center-crops it to a square,
// resizes smoothly to 256x256, and saves it as a clean PNG in destDir.
func ProcessAvatarImage(r io.Reader, destDir string, userID int64) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 8<<20)) // 8 MB max
	if err != nil {
		return "", err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", ErrInvalidImage
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 16 || h < 16 {
		return "", fmt.Errorf("image is too small; please upload a clearer profile picture")
	}

	// Center-crop to square
	side := w
	if h < side {
		side = h
	}
	offX := b.Min.X + (w-side)/2
	offY := b.Min.Y + (h-side)/2

	sq := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			sq.SetNRGBA(x, y, color.NRGBAModel.Convert(img.At(offX+x, offY+y)).(color.NRGBA))
		}
	}

	const outSize = 256
	out := resizeSquare(sq, outSize)

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	filename := fmt.Sprintf("avatar_u%d_%d.png", userID, time.Now().UnixNano())
	fullPath := filepath.Join(destDir, filename)

	f, err := os.Create(fullPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if err := png.Encode(f, out); err != nil {
		return "", err
	}
	return filename, nil
}

func resizeSquare(src *image.NRGBA, size int) *image.NRGBA {
	sb := src.Bounds()
	sw := sb.Dx()
	if sw == size {
		return src
	}
	scale := float64(size) / float64(sw)
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		sy := (float64(y)+0.5)/scale - 0.5
		y0 := clampInt(int(math.Floor(sy)), 0, sw-1)
		y1 := clampInt(y0+1, 0, sw-1)
		fy := sy - float64(y0)
		for x := 0; x < size; x++ {
			sx := (float64(x)+0.5)/scale - 0.5
			x0 := clampInt(int(math.Floor(sx)), 0, sw-1)
			x1 := clampInt(x0+1, 0, sw-1)
			fx := sx - float64(x0)

			c00 := src.NRGBAAt(x0, y0)
			c10 := src.NRGBAAt(x1, y0)
			c01 := src.NRGBAAt(x0, y1)
			c11 := src.NRGBAAt(x1, y1)
			dst.SetNRGBA(x, y, bilerp(c00, c10, c01, c11, fx, fy))
		}
	}
	return dst
}
