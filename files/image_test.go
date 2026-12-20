package files

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func sampleImage(t *testing.T, width, height int) []byte {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			canvas.Set(x, y, color.RGBA{R: uint8(x * 20), G: uint8(y * 20), B: 120, A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, canvas); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestResizeImageContainAndThumbnail(t *testing.T) {
	content := sampleImage(t, 40, 20)
	resized, format, err := ResizeImage(content, 20, 20)
	if err != nil {
		t.Fatal(err)
	}
	if format != "png" {
		t.Fatalf("format = %q", format)
	}
	width, height, _, err := ImageDimensions(resized)
	if err != nil {
		t.Fatal(err)
	}
	if width != 20 || height != 10 {
		t.Fatalf("contain dimensions = %dx%d, want 20x10", width, height)
	}
	thumb, _, err := Thumbnail(content, 10)
	if err != nil {
		t.Fatal(err)
	}
	width, height, _, err = ImageDimensions(thumb)
	if err != nil || width != 10 || height != 5 {
		t.Fatalf("thumbnail = %dx%d, %v", width, height, err)
	}
}

func TestResizeImageFitModesAndFormat(t *testing.T) {
	content := sampleImage(t, 40, 20)
	cover, _, err := Resize(content, ResizeOptions{Width: 10, Height: 10, Fit: "cover"})
	if err != nil {
		t.Fatal(err)
	}
	if width, height, _, err := ImageDimensions(cover); err != nil || width != 10 || height != 10 {
		t.Fatalf("cover dimensions = %dx%d, %v", width, height, err)
	}
	fill, _, err := Resize(content, ResizeOptions{Width: 10, Height: 10, Fit: "fill"})
	if err != nil {
		t.Fatal(err)
	}
	if width, height, _, err := ImageDimensions(fill); err != nil || width != 10 || height != 10 {
		t.Fatalf("fill dimensions = %dx%d, %v", width, height, err)
	}
	encoded, format, err := Resize(content, ResizeOptions{Width: 8, Height: 8, Format: "jpg", Quality: 70})
	if err != nil || format != "jpeg" {
		t.Fatalf("jpeg encode = %q, %v", format, err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(encoded))
	if err != nil || decoded.Bounds().Dx() != 8 || decoded.Bounds().Dy() != 4 {
		t.Fatalf("jpeg dimensions = %v, %v", decoded.Bounds(), err)
	}
}

func TestResizeImageErrors(t *testing.T) {
	content := sampleImage(t, 4, 4)
	if _, _, err := Resize(content, ResizeOptions{}); err == nil {
		t.Fatal("empty dimensions accepted")
	}
	if _, _, err := Resize(content, ResizeOptions{Width: -1}); err == nil {
		t.Fatal("negative dimensions accepted")
	}
	if _, _, err := Resize(content, ResizeOptions{Width: 2, Height: 2, Fit: "stretch"}); err == nil {
		t.Fatal("unknown fit accepted")
	}
	if _, _, err := Resize(content, ResizeOptions{Width: 2, Fit: "cover"}); err == nil {
		t.Fatal("cover without both dimensions accepted")
	}
	if _, _, err := Resize(content, ResizeOptions{Width: 2, Height: 2, Format: "webp"}); err == nil {
		t.Fatal("unknown format accepted")
	}
	if _, _, err := Resize([]byte("not an image"), ResizeOptions{Width: 2}); err == nil {
		t.Fatal("invalid content accepted")
	}
	if _, _, err := Thumbnail(content, 0); err == nil {
		t.Fatal("zero thumbnail size accepted")
	}
	if _, _, err := Resize(content, ResizeOptions{Width: 2, Height: 2, Fit: "contain"}); err != nil {
		t.Fatalf("contain failed: %v", err)
	}
}
