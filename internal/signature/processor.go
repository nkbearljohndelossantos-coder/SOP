package signature

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrEmptySignature = errors.New("signature image is empty or contains no visible ink")
	ErrInvalidImage   = errors.New("unsupported image format; please upload PNG or JPG")
)

// Official NKB Royal Blue Pen Ink (#1442A8)
const (
	blueInkR = 20.0
	blueInkG = 66.0
	blueInkB = 168.0
)

func toOfficialBlueInk(c color.NRGBA) color.NRGBA {
	if c.A == 0 {
		return color.NRGBA{}
	}
	// Preserve subtle natural stroke lightness variation while enforcing rich Royal Blue ink
	lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
	tint := 0.0
	if lum > 80 {
		tint = math.Min(0.28, (lum-80.0)/500.0)
	}
	r := blueInkR + (255.0-blueInkR)*tint
	g := blueInkG + (255.0-blueInkG)*tint
	b := blueInkB + (255.0-blueInkB)*tint
	return color.NRGBA{
		R: uint8(clampInt(int(math.Round(r)), 0, 255)),
		G: uint8(clampInt(int(math.Round(g)), 0, 255)),
		B: uint8(clampInt(int(math.Round(b)), 0, 255)),
		A: c.A,
	}
}

// NormalizeDirToBlueInk converts any existing non-blue signature PNGs in signDir to Official Blue Ink in-place.
// Returns the number of signature files converted.
func NormalizeDirToBlueInk(signDir string) int {
	entries, err := os.ReadDir(signDir)
	if err != nil {
		return 0
	}
	converted := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".png") {
			continue
		}
		full := filepath.Join(signDir, e.Name())
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			continue
		}
		b := img.Bounds()
		var sumR, sumB float64
		var count int
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				if c.A > 40 {
					sumR += float64(c.R)
					sumB += float64(c.B)
					count++
				}
			}
		}
		if count == 0 {
			continue
		}
		// Skip if already clearly blue ink
		if (sumB/float64(count))-(sumR/float64(count)) > 90 {
			continue
		}
		dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				dst.SetNRGBA(x-b.Min.X, y-b.Min.Y, toOfficialBlueInk(c))
			}
		}
		var out bytes.Buffer
		if err := png.Encode(&out, dst); err == nil {
			if err := os.WriteFile(full, out.Bytes(), 0o644); err == nil {
				converted++
			}
		}
	}
	return converted
}

// ProcessCanvasDataURL decodes a base64 PNG data URL from the HTML5 signature pad,
// trims empty margins, normalizes size, and writes a clean transparent PNG.
func ProcessCanvasDataURL(dataURL, destDir string, userID int64) (string, error) {
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(dataURL, prefix) {
		return "", ErrInvalidImage
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, prefix))
	if err != nil {
		return "", fmt.Errorf("decode base64 signature: %w", err)
	}
	return processImageBytes(raw, destDir, userID, false)
}

// ProcessUploadedImage decodes an uploaded PNG or JPEG signature image,
// strips white/light-gray paper background into transparent alpha,
// trims empty margins, normalizes size, and saves a clean transparent PNG.
func ProcessUploadedImage(r io.Reader, destDir string, userID int64) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 8<<20)) // 8 MB max
	if err != nil {
		return "", err
	}
	return processImageBytes(raw, destDir, userID, true)
}

func processImageBytes(raw []byte, destDir string, userID int64, stripWhiteBg bool) (string, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", ErrInvalidImage
	}

	rgba := toCleanNRGBA(img, stripWhiteBg)
	trimmed, ok := trimTransparent(rgba, 14)
	if !ok {
		return "", ErrEmptySignature
	}

	normalized := resizeToFit(trimmed, 640, 220)

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	filename := fmt.Sprintf("sig_u%d_%d.png", userID, time.Now().UnixNano())
	fullPath := filepath.Join(destDir, filename)

	f, err := os.Create(fullPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if err := png.Encode(f, normalized); err != nil {
		return "", err
	}
	return filename, nil
}

// toCleanNRGBA converts any image to NRGBA and optionally turns light paper backgrounds transparent.
func toCleanNRGBA(src image.Image, stripWhiteBg bool) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))

	// Detect if the uploaded PNG already has transparency; if mostly opaque, strip white background.
	transparentPixels := 0
	totalPixels := b.Dx() * b.Dy()
	if stripWhiteBg && totalPixels > 0 {
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				_, _, _, a := src.At(x, y).RGBA()
				if a < 0x8000 {
					transparentPixels++
				}
			}
		}
		// If image already has meaningful transparency (>25%), preserve its alpha and only gently drop pure white
		if float64(transparentPixels)/float64(totalPixels) > 0.25 {
			stripWhiteBg = false
		}
	}

	// Estimate paper brightness from histogram (80th percentile) so shadowed phone photos strip cleanly
	bgCutoff := 215.0
	featherLo := 165.0
	if stripWhiteBg && totalPixels > 0 {
		var hist [256]int
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
				lum := int(math.Round(0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)))
				hist[clampInt(lum, 0, 255)]++
			}
		}
		target := int(float64(totalPixels) * 0.80)
		acc := 0
		p80 := 255
		for i := 0; i < 256; i++ {
			acc += hist[i]
			if acc >= target {
				p80 = i
				break
			}
		}
		if p80 < 235 && p80 > 130 {
			bgCutoff = math.Max(130, float64(p80)-28.0)
			featherLo = math.Max(90, bgCutoff-45.0)
		}
	}

	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
			if stripWhiteBg {
				// Perceived luminance (0..255)
				lum := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
				// Smoothly remove white/shadowed paper background
				if lum >= bgCutoff {
					c.A = 0
				} else if lum >= featherLo {
					// Anti-aliased smooth feathering for crisp edges
					alphaFactor := (bgCutoff - lum) / (bgCutoff - featherLo)
					c.A = uint8(math.Round(float64(c.A) * alphaFactor))
				}
			}
			// Always enforce Official Blue Ink on every visible signature pixel (black/gray/any upload -> Blue!)
			if c.A > 0 {
				c = toOfficialBlueInk(c)
			}
			dst.SetNRGBA(x-b.Min.X, y-b.Min.Y, c)
		}
	}
	return dst
}

// trimTransparent crops empty transparent border pixels and adds clean uniform padding.
func trimTransparent(src *image.NRGBA, pad int) (*image.NRGBA, bool) {
	b := src.Bounds()
	minX, minY := b.Max.X, b.Max.Y
	maxX, maxY := b.Min.X, b.Min.Y
	inkCount := 0

	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := src.NRGBAAt(x, y)
			if c.A > 20 {
				inkCount++
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x > maxX {
					maxX = x
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}

	if inkCount < 15 || maxX < minX || maxY < minY {
		return nil, false
	}

	w := (maxX - minX + 1) + pad*2
	h := (maxY - minY + 1) + pad*2
	out := image.NewNRGBA(image.Rect(0, 0, w, h))

	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			out.SetNRGBA(x-minX+pad, y-minY+pad, src.NRGBAAt(x, y))
		}
	}
	return out, true
}

// resizeToFit downscales using bilinear interpolation if larger than maxW x maxH.
func resizeToFit(src *image.NRGBA, maxW, maxH int) *image.NRGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= maxW && sh <= maxH {
		return src
	}

	scale := math.Min(float64(maxW)/float64(sw), float64(maxH)/float64(sh))
	dw := int(math.Max(1, math.Round(float64(sw)*scale)))
	dh := int(math.Max(1, math.Round(float64(sh)*scale)))

	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := (float64(y)+0.5)/scale - 0.5
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		fy := sy - float64(y0)
		y0 = clampInt(y0, 0, sh-1)
		y1 = clampInt(y1, 0, sh-1)

		for x := 0; x < dw; x++ {
			sx := (float64(x)+0.5)/scale - 0.5
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			fx := sx - float64(x0)
			x0 = clampInt(x0, 0, sw-1)
			x1 = clampInt(x1, 0, sw-1)

			c00 := src.NRGBAAt(x0, y0)
			c10 := src.NRGBAAt(x1, y0)
			c01 := src.NRGBAAt(x0, y1)
			c11 := src.NRGBAAt(x1, y1)

			dst.SetNRGBA(x, y, bilerp(c00, c10, c01, c11, fx, fy))
		}
	}
	return dst
}

func bilerp(c00, c10, c01, c11 color.NRGBA, fx, fy float64) color.NRGBA {
	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy

	// Premultiply alpha for clean edge interpolation
	a := float64(c00.A)*w00 + float64(c10.A)*w10 + float64(c01.A)*w01 + float64(c11.A)*w11
	if a < 1 {
		return color.NRGBA{}
	}
	r := (float64(c00.R)*float64(c00.A)*w00 + float64(c10.R)*float64(c10.A)*w10 + float64(c01.R)*float64(c01.A)*w01 + float64(c11.R)*float64(c11.A)*w11) / a
	g := (float64(c00.G)*float64(c00.A)*w00 + float64(c10.G)*float64(c10.A)*w10 + float64(c01.G)*float64(c01.A)*w01 + float64(c11.G)*float64(c11.A)*w11) / a
	b := (float64(c00.B)*float64(c00.A)*w00 + float64(c10.B)*float64(c10.A)*w10 + float64(c01.B)*float64(c01.A)*w01 + float64(c11.B)*float64(c11.A)*w11) / a

	return color.NRGBA{
		R: uint8(clampInt(int(math.Round(r)), 0, 255)),
		G: uint8(clampInt(int(math.Round(g)), 0, 255)),
		B: uint8(clampInt(int(math.Round(b)), 0, 255)),
		A: uint8(clampInt(int(math.Round(a)), 0, 255)),
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
