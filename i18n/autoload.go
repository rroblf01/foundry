package i18n

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/rroblf01/foundry/v2/conf"
)

var (
	autoloadMu        sync.Mutex
	autoloadSignature string
	autoloadDisabled  bool
	bundleMu          sync.RWMutex
)

func currentBundle() *Bundle {
	bundleMu.RLock()
	defer bundleMu.RUnlock()
	return DefaultBundle
}

// LoadCatalogs loads every .mo (preferred) or .po catalog under
// <root>/<locale>/LC_MESSAGES/ and returns a bundle.
func LoadCatalogs(roots []string, defaultLocale string) (*Bundle, error) {
	if defaultLocale == "" {
		defaultLocale = "en"
	}
	bundle := NewBundle(defaultLocale)
	catalogs := make(map[string]*Catalog)
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			locale := entry.Name()
			messages := filepath.Join(root, locale, "LC_MESSAGES")
			info, err := os.Stat(messages)
			if err != nil || !info.IsDir() {
				continue
			}
			files, err := catalogFiles(messages)
			if err != nil {
				return nil, err
			}
			for _, path := range files {
				catalog, err := loadCatalogFile(locale, path)
				if err != nil {
					return nil, fmt.Errorf("i18n: %s: %w", path, err)
				}
				if catalogs[locale] == nil {
					catalogs[locale] = NewCatalog(locale)
				}
				mergeCatalog(catalogs[locale], catalog)
			}
		}
	}
	locales := make([]string, 0, len(catalogs))
	for locale := range catalogs {
		locales = append(locales, locale)
	}
	sort.Strings(locales)
	for _, locale := range locales {
		bundle.Add(catalogs[locale])
	}
	return bundle, nil
}

func catalogFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	byBase := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".mo" && ext != ".po" {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		current, exists := byBase[base]
		if !exists || (ext == ".mo" && strings.EqualFold(filepath.Ext(current), ".po")) {
			byBase[base] = filepath.Join(dir, name)
		}
	}
	files := make([]string, 0, len(byBase))
	for _, path := range byBase {
		files = append(files, path)
	}
	sort.Strings(files)
	return files, nil
}

func loadCatalogFile(locale, path string) (*Catalog, error) {
	if strings.EqualFold(filepath.Ext(path), ".mo") {
		return LoadMOFile(locale, path)
	}
	return LoadPOFile(locale, path)
}

func mergeCatalog(target, source *Catalog) {
	if source.Header != "" {
		target.Header = source.Header
	}
	if len(source.HeaderComments) > 0 {
		target.HeaderComments = append([]string(nil), source.HeaderComments...)
	}
	for key, message := range source.Messages {
		target.Messages[key] = message
	}
	for key, message := range source.Obsolete {
		target.Obsolete[key] = message
	}
}

// LoadConfiguredCatalogs loads LocalePaths from the active configuration and
// installs the result as DefaultBundle.
func LoadConfiguredCatalogs() error {
	settings, ok := conf.Lookup()
	if !ok || len(settings.LocalePaths) == 0 {
		return nil
	}
	bundle, err := LoadCatalogs(settings.LocalePaths, settings.LanguageCode)
	if err != nil {
		return err
	}
	bundleMu.Lock()
	DefaultBundle = bundle
	bundleMu.Unlock()
	autoloadMu.Lock()
	autoloadSignature = catalogSignature(settings)
	autoloadMu.Unlock()
	return nil
}

// EnsureLoaded lazily loads LocalePaths when they have not been loaded yet or
// the configuration changed.
func EnsureLoaded() {
	settings, ok := conf.Lookup()
	if !ok || len(settings.LocalePaths) == 0 {
		return
	}
	autoloadMu.Lock()
	if autoloadDisabled || autoloadSignature == catalogSignature(settings) {
		autoloadMu.Unlock()
		return
	}
	autoloadMu.Unlock()
	_ = LoadConfiguredCatalogs()
}

func catalogSignature(settings *conf.Settings) string {
	return settings.LanguageCode + "\x00" + strings.Join(settings.LocalePaths, "\x00")
}

// Reset restores the default empty bundle and re-enables lazy loading. It is
// intended for tests and embedding.
func Reset() {
	bundleMu.Lock()
	DefaultBundle = NewBundle("en")
	bundleMu.Unlock()
	autoloadMu.Lock()
	autoloadSignature = ""
	autoloadDisabled = false
	autoloadMu.Unlock()
}
