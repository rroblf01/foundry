package cache

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrClearUnsupported is returned by NamespaceCache.Clear when the wrapped
// backend cannot remove a single namespace.
var ErrClearUnsupported = errors.New("cache: backend cannot clear a namespace")

// prefixClearer removes the entries whose key starts with prefix.
type prefixClearer interface {
	clearPrefix(ctx context.Context, prefix string) error
}

// ttlReader reports the lifetime left for key: negative means no expiry, zero
// means the key is gone and ok false means it is unknown.
type ttlReader interface {
	remainingTTL(ctx context.Context, key string) (ttl time.Duration, ok bool)
}

func clearPrefix(ctx context.Context, c Cache, prefix string) error {
	if clearer, ok := c.(prefixClearer); ok {
		return clearer.clearPrefix(ctx, prefix)
	}
	return fmt.Errorf("%w: %T", ErrClearUnsupported, c)
}

// escapeKey writes the characters memcached and redis may reject, and the
// escape character itself, as ~xx. It is reversible, so distinct keys stay
// distinct and a prefix of a key stays a prefix of its escaped form.
func escapeKey(key string) string {
	const digits = "0123456789abcdef"
	var builder strings.Builder
	for i := 0; i < len(key); i++ {
		if b := key[i]; b <= ' ' || b == '\x7f' || b == '~' {
			builder.Write([]byte{'~', digits[b>>4], digits[b&0x0f]})
		} else {
			builder.WriteByte(b)
		}
	}
	return builder.String()
}

// keyScope is the storage key prefix shared by a backend's prefix and version.
func keyScope(prefix string, version int) string {
	if version < 1 {
		version = 1
	}
	scope := strconv.Itoa(version) + ":"
	if prefix != "" {
		scope = prefix + ":" + scope
	}
	return escapeKey(scope)
}

// storagePrefix is the start of every storage key whose key starts with prefix.
func storagePrefix(scope, prefix string) (string, error) {
	full := scope + escapeKey(prefix)
	if len(full) > maxKeyHead {
		return "", fmt.Errorf("%w: prefix is longer than %d bytes", ErrClearUnsupported, maxKeyHead)
	}
	return full, nil
}
