package cache

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"time"
)

func init() {
	// Common fixture/cache value types. Applications with custom structs can
	// register them with encoding/gob before using file or database caches.
	gob.Register(int(0))
	gob.Register(int64(0))
	gob.Register(uint64(0))
	gob.Register(float64(0))
	gob.Register("")
	gob.Register(true)
	gob.Register([]byte(nil))
	gob.Register(time.Time{})
	gob.Register(map[string]any{})
	gob.Register([]any{})
}

type gobValue struct {
	Value any
}

func encodeValue(value any) ([]byte, error) {
	var buffer bytes.Buffer
	if err := gob.NewEncoder(&buffer).Encode(gobValue{Value: value}); err != nil {
		return nil, fmt.Errorf("cache: encode value: %w", err)
	}
	return buffer.Bytes(), nil
}

func decodeValue(data []byte) (any, error) {
	var value gobValue
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&value); err != nil {
		return nil, fmt.Errorf("cache: decode value: %w", err)
	}
	return value.Value, nil
}

func versionedKey(prefix string, version int, key string) string {
	if version < 1 {
		version = 1
	}
	if prefix == "" {
		return sanitizeKey(fmt.Sprintf("%d:%s", version, key))
	}
	return sanitizeKey(fmt.Sprintf("%s:%d:%s", prefix, version, key))
}
