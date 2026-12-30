package files

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	_ "image/gif"
	"image/jpeg"
	_ "image/jpeg"
	"image/png"
	"math"
	"strings"
)

func imageConfig(content []byte) (image.Config, string, error) {
	return image.DecodeConfig(bytes.NewReader(content))
}

// ImageDimensions returns the pixel width and height and the detected format.
func ImageDimensions(content []byte) (int, int, string, error) {
	config, format, err := imageConfig(content)
	if err != nil {
		return 0, 0, "", err
	}
	return config.Width, config.Height, format, nil
}

// ResizeOptions controls Resize.
type ResizeOptions struct {
	// Width and Height are the target box in pixels. A zero dimension is
	// derived from the source aspect ratio.
	Width  int
	Height int
	// Fit is "contain" (default, preserve aspect inside the box), "cover"
	// (preserve aspect and crop to fill the box) or "fill" (stretch).
	Fit string
	// Format overrides the output format ("jpeg", "png" or "gif"). It defaults
	// to the source format.
	Format string
	// Quality is the JPEG quality (1-100). Zero defaults to 85.
	Quality int
	// MaxPixels bounds the width times height of both the source and the
	// result, so that a small file cannot exhaust memory. Zero defaults to
	// DefaultMaxImagePixels; a negative value removes the limit.
	MaxPixels int64
}

// DefaultMaxImagePixels is the image size Resize accepts by default.
const DefaultMaxImagePixels = 50_000_000

// ErrImageTooLarge is returned by Resize for images over the pixel limit.
var ErrImageTooLarge = errors.New("files: image exceeds the pixel limit")

// ResizeImage resizes content preserving aspect ratio inside a width x height
// box.
func ResizeImage(content []byte, width, height int) ([]byte, string, error) {
	return Resize(content, ResizeOptions{Width: width, Height: height})
}

// Thumbnail scales content so its longest side is size pixels, preserving
// aspect ratio.
func Thumbnail(content []byte, size int) ([]byte, string, error) {
	if size <= 0 {
		return nil, "", errors.New("files: thumbnail size must be positive")
	}
	return Resize(content, ResizeOptions{Width: size, Height: size})
}

// Resize decodes content, resizes it and re-encodes it. It supports JPEG, PNG
// and GIF using only the standard library.
func Resize(content []byte, options ResizeOptions) ([]byte, string, error) {
	if options.Width <= 0 && options.Height <= 0 {
		return nil, "", errors.New("files: resize requires Width or Height")
	}
	if options.Width < 0 || options.Height < 0 {
		return nil, "", errors.New("files: resize dimensions cannot be negative")
	}
	maxPixels := options.MaxPixels
	if maxPixels == 0 {
		maxPixels = DefaultMaxImagePixels
	}
	tooLarge := func(width, height int) bool {
		return maxPixels > 0 && width > 0 && height > 0 && int64(width) > maxPixels/int64(height)
	}
	config, _, err := imageConfig(content)
	if err != nil {
		return nil, "", fmt.Errorf("files: decode image: %w", err)
	}
	if tooLarge(config.Width, config.Height) {
		return nil, "", ErrImageTooLarge
	}
	source, format, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return nil, "", fmt.Errorf("files: decode image: %w", err)
	}
	bounds := source.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, "", errors.New("files: image has no pixels")
	}
	fit := strings.ToLower(strings.TrimSpace(options.Fit))
	if fit == "" {
		fit = "contain"
	}
	dstW, dstH := options.Width, options.Height
	cropX0, cropY0 := 0.0, 0.0
	cropW, cropH := float64(srcW), float64(srcH)
	switch fit {
	case "contain":
		if dstW <= 0 {
			dstW = int(math.Round(float64(srcW) * float64(dstH) / float64(srcH)))
		}
		if dstH <= 0 {
			dstH = int(math.Round(float64(srcH) * float64(dstW) / float64(srcW)))
		}
		scale := math.Min(float64(dstW)/float64(srcW), float64(dstH)/float64(srcH))
		dstW = int(math.Max(1, math.Round(float64(srcW)*scale)))
		dstH = int(math.Max(1, math.Round(float64(srcH)*scale)))
	case "cover":
		if dstW <= 0 || dstH <= 0 {
			return nil, "", errors.New("files: cover fit requires Width and Height")
		}
		srcAspect := float64(srcW) / float64(srcH)
		dstAspect := float64(dstW) / float64(dstH)
		if srcAspect > dstAspect {
			cropW = float64(srcH) * dstAspect
			cropX0 = (float64(srcW) - cropW) / 2
		} else if srcAspect < dstAspect {
			cropH = float64(srcW) / dstAspect
			cropY0 = (float64(srcH) - cropH) / 2
		}
	case "fill":
		if dstW <= 0 {
			dstW = int(math.Round(float64(srcW) * float64(dstH) / float64(srcH)))
		}
		if dstH <= 0 {
			dstH = int(math.Round(float64(srcH) * float64(dstW) / float64(srcW)))
		}
	default:
		return nil, "", fmt.Errorf("files: unknown resize fit %q", options.Fit)
	}
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}
	if tooLarge(dstW, dstH) {
		return nil, "", ErrImageTooLarge
	}
	output := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	scaleX := cropW / float64(dstW)
	scaleY := cropH / float64(dstH)
	for y := 0; y < dstH; y++ {
		sy := cropY0 + (float64(y)+0.5)*scaleY - 0.5
		for x := 0; x < dstW; x++ {
			sx := cropX0 + (float64(x)+0.5)*scaleX - 0.5
			output.SetNRGBA(x, y, bilinearSample(source, bounds.Min.X, bounds.Min.Y, srcW, srcH, sx, sy))
		}
	}
	outputFormat := strings.ToLower(strings.TrimSpace(options.Format))
	if outputFormat == "" {
		outputFormat = strings.ToLower(format)
	}
	if outputFormat == "jpg" {
		outputFormat = "jpeg"
	}
	var encoded bytes.Buffer
	switch outputFormat {
	case "jpeg":
		quality := options.Quality
		if quality <= 0 || quality > 100 {
			quality = 85
		}
		if err := jpeg.Encode(&encoded, output, &jpeg.Options{Quality: quality}); err != nil {
			return nil, "", err
		}
	case "png":
		if err := png.Encode(&encoded, output); err != nil {
			return nil, "", err
		}
	case "gif":
		if err := gif.Encode(&encoded, output, nil); err != nil {
			return nil, "", err
		}
	default:
		return nil, "", fmt.Errorf("files: unsupported output image format %q", outputFormat)
	}
	return encoded.Bytes(), outputFormat, nil
}

func bilinearSample(source image.Image, minX, minY, width, height int, sx, sy float64) color.NRGBA {
	x0 := int(math.Floor(sx))
	y0 := int(math.Floor(sy))
	fx := sx - float64(x0)
	fy := sy - float64(y0)
	clamp := func(value, max int) int {
		if value < 0 {
			return 0
		}
		if value >= max {
			return max - 1
		}
		return value
	}
	sample := func(x, y int) color.NRGBA {
		return color.NRGBAModel.Convert(source.At(minX+clamp(x, width), minY+clamp(y, height))).(color.NRGBA)
	}
	c00 := sample(x0, y0)
	c10 := sample(x0+1, y0)
	c01 := sample(x0, y0+1)
	c11 := sample(x0+1, y0+1)
	mix := func(a, b uint8) float64 {
		return float64(a)*(1-fx) + float64(b)*fx
	}
	interpolate := func(topLeft, topRight, bottomLeft, bottomRight uint8) uint8 {
		top := mix(topLeft, topRight)
		bottom := mix(bottomLeft, bottomRight)
		return uint8(math.Round(top*(1-fy) + bottom*fy))
	}
	return color.NRGBA{
		R: interpolate(c00.R, c10.R, c01.R, c11.R),
		G: interpolate(c00.G, c10.G, c01.G, c11.G),
		B: interpolate(c00.B, c10.B, c01.B, c11.B),
		A: interpolate(c00.A, c10.A, c01.A, c11.A),
	}
}
