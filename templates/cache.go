package templates

import (
	stdcontext "context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/cache"
)

type fragmentFlight struct {
	done  chan struct{}
	value string
	err   error
}

func (e *Engine) fragmentPrefix() string {
	prefix := strings.TrimSpace(e.FragmentCachePrefix)
	if prefix == "" {
		prefix = "foundry:template"
	}
	return prefix
}

func (e *Engine) fragmentKey(key string) string {
	return e.fragmentPrefix() + ":" + key
}

func (e *Engine) fragmentGet(key string) (string, bool) {
	if e == nil || e.FragmentCache == nil {
		return "", false
	}
	value, ok := e.FragmentCache.Get(stdcontext.Background(), e.fragmentKey(key))
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	if !ok {
		_ = e.FragmentCache.Delete(stdcontext.Background(), e.fragmentKey(key))
		return "", false
	}
	return text, true
}

func (e *Engine) fragmentSet(key, value string, timeout time.Duration, tags []string) error {
	if e == nil || e.FragmentCache == nil {
		return nil
	}
	ctx := stdcontext.Background()
	if len(tags) > 0 {
		namespaced := cache.NewNamespaceCache(e.FragmentCache, e.fragmentPrefix())
		return cache.NewTaggedCache(namespaced).SetWithTags(ctx, key, value, timeout, tags...)
	}
	return e.FragmentCache.Set(ctx, e.fragmentKey(key), value, timeout)
}

// InvalidateFragmentTag removes every cached template fragment associated
// with tag. It requires Engine.FragmentCache to be configured.
func (e *Engine) InvalidateFragmentTag(ctx stdcontext.Context, tag string) error {
	if e == nil || e.FragmentCache == nil {
		return fmt.Errorf("templates: fragment cache is not configured")
	}
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return fmt.Errorf("templates: fragment cache tag is empty")
	}
	namespaced := cache.NewNamespaceCache(e.FragmentCache, e.fragmentPrefix())
	return cache.NewTaggedCache(namespaced).InvalidateTag(ctx, tag)
}

func (e *Engine) finishFragment(key string, flight *fragmentFlight, value string, err error) {
	e.fragmentMu.Lock()
	flight.value = value
	flight.err = err
	if e.fragmentFlights[key] == flight {
		delete(e.fragmentFlights, key)
	}
	e.fragmentMu.Unlock()
	close(flight.done)
}

func (e *Engine) renderFragment(node cacheNode, state *renderState, ctx *context) (string, time.Duration, []string, error) {
	timeoutValue, err := eval(node.timeout, state, ctx)
	if err != nil {
		return "", 0, nil, fmt.Errorf("line %d: %w", node.line, err)
	}
	timeout, err := parseFragmentTimeout(timeoutValue)
	if err != nil {
		return "", 0, nil, fmt.Errorf("line %d: %w", node.line, err)
	}
	tags := make([]string, 0, len(node.tags))
	for _, tagExpr := range node.tags {
		value, err := eval(tagExpr, state, ctx)
		if err != nil {
			return "", 0, nil, fmt.Errorf("line %d: %w", node.line, err)
		}
		tag := strings.TrimSpace(fmt.Sprint(value))
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	var builder strings.Builder
	if err := renderNodes(node.body, state, ctx, &builder); err != nil {
		return "", 0, nil, err
	}
	return builder.String(), timeout, tags, nil
}

func (e *Engine) renderCacheNode(node cacheNode, state *renderState, ctx *context, w io.Writer) error {
	if e == nil || e.FragmentCache == nil {
		return renderNodes(node.body, state, ctx, w)
	}
	keyValue, err := eval(node.key, state, ctx)
	if err != nil {
		return fmt.Errorf("line %d: %w", node.line, err)
	}
	if keyValue == nil {
		return fmt.Errorf("line %d: cache key is empty", node.line)
	}
	key := strings.TrimSpace(fmt.Sprint(keyValue))
	if key == "" {
		return fmt.Errorf("line %d: cache key is empty", node.line)
	}
	if cached, ok := e.fragmentGet(key); ok {
		_, err := w.Write([]byte(cached))
		return err
	}
	e.fragmentMu.Lock()
	if e.fragmentFlights == nil {
		e.fragmentFlights = make(map[string]*fragmentFlight)
	}
	if existing := e.fragmentFlights[key]; existing != nil {
		e.fragmentMu.Unlock()
		<-existing.done
		if existing.err != nil {
			return existing.err
		}
		_, err := w.Write([]byte(existing.value))
		return err
	}
	flight := &fragmentFlight{done: make(chan struct{})}
	e.fragmentFlights[key] = flight
	e.fragmentMu.Unlock()

	// Another render may have populated the entry between the lookup and the
	// flight registration.
	if cached, ok := e.fragmentGet(key); ok {
		e.finishFragment(key, flight, cached, nil)
		_, err := w.Write([]byte(cached))
		return err
	}
	value, timeout, tags, renderErr := e.renderFragment(node, state, ctx)
	if renderErr == nil {
		// Cache failures must not break page rendering.
		_ = e.fragmentSet(key, value, timeout, tags)
	}
	e.finishFragment(key, flight, value, renderErr)
	if renderErr != nil {
		return renderErr
	}
	_, err = w.Write([]byte(value))
	return err
}

func parseFragmentTimeout(value any) (time.Duration, error) {
	var timeout time.Duration
	switch typed := value.(type) {
	case time.Duration:
		timeout = typed
	case int:
		timeout = time.Duration(typed) * time.Second
	case int8:
		timeout = time.Duration(typed) * time.Second
	case int16:
		timeout = time.Duration(typed) * time.Second
	case int32:
		timeout = time.Duration(typed) * time.Second
	case int64:
		timeout = time.Duration(typed) * time.Second
	case uint:
		timeout = time.Duration(typed) * time.Second
	case uint16:
		timeout = time.Duration(typed) * time.Second
	case uint32:
		timeout = time.Duration(typed) * time.Second
	case uint64:
		timeout = time.Duration(typed) * time.Second
	case float32:
		timeout = time.Duration(float64(typed) * float64(time.Second))
	case float64:
		timeout = time.Duration(typed * float64(time.Second))
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, fmt.Errorf("cache timeout is empty")
		}
		parsed, err := time.ParseDuration(text)
		if err != nil {
			seconds, parseErr := parseFloatSeconds(text)
			if parseErr != nil {
				return 0, fmt.Errorf("invalid cache timeout %q", typed)
			}
			parsed = time.Duration(seconds * float64(time.Second))
		}
		timeout = parsed
	default:
		return 0, fmt.Errorf("cache timeout must be a duration or seconds, got %T", value)
	}
	if timeout <= 0 {
		return 0, fmt.Errorf("cache timeout must be positive")
	}
	return timeout, nil
}

func parseFloatSeconds(text string) (float64, error) {
	return strconv.ParseFloat(text, 64)
}
