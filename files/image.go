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
