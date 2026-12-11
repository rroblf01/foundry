package files

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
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
