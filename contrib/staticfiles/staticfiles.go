// Package staticfiles implements static-file discovery and collectstatic, the
// counterpart of django.contrib.staticfiles.
package staticfiles

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/conf"
)

// Finder locates static files by relative path.
type Finder interface {
	// Find returns the absolute source path for a relative static path.
	Find(name string) (string, bool)
	// List returns every relative file path provided by the finder.
	List() ([]string, error)
}

// FileSystemFinder searches an ordered list of directories.
type FileSystemFinder struct {
	Dirs []string
}

// Find implements Finder.
func (f FileSystemFinder) Find(name string) (string, bool) {
	clean, err := cleanRelative(name)
	if err != nil {
		return "", false
	}
	for _, root := range f.Dirs {
		candidate := filepath.Join(root, filepath.FromSlash(clean))
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

// List implements Finder.
func (f FileSystemFinder) List() ([]string, error) {
	var out []string
	for _, root := range f.Dirs {
		files, err := listFiles(root)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return uniqueSorted(out), nil
}

// AppDirectoriesFinder searches <app>/static inside the application path.
type AppDirectoriesFinder struct {
	Apps   []apps.Config
	Subdir string
}

// Find implements Finder.
func (f AppDirectoriesFinder) Find(name string) (string, bool) {
	clean, err := cleanRelative(name)
	if err != nil {
		return "", false
	}
	subdir := f.Subdir
	if subdir == "" {
		subdir = "static"
	}
	for _, app := range f.Apps {
		if app.Path == "" {
			continue
		}
		candidate := filepath.Join(app.Path, subdir, filepath.FromSlash(clean))
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

// List implements Finder.
func (f AppDirectoriesFinder) List() ([]string, error) {
	subdir := f.Subdir
	if subdir == "" {
		subdir = "static"
	}
	var out []string
	for _, app := range f.Apps {
		if app.Path == "" {
			continue
		}
		files, err := listFiles(filepath.Join(app.Path, subdir))
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return uniqueSorted(out), nil
}

// Options controls Collect.
type Options struct {
	Clear   bool
	DryRun  bool
	Verbose bool
	Ignore  []string
	Finders []Finder
	// Hashed writes content-addressed copies and a staticfiles.json manifest.
	Hashed bool
	// Precompress writes gzip-compressed .gz siblings for compressible assets.
	Precompress bool
	// ManifestPath overrides the manifest file name inside StaticRoot.
	ManifestPath string
}

// Result describes what Collect did.
type Result struct {
	Copied        int
	Skipped       int
	Precompressed int
	Removed       bool
	Messages      []string
	Manifest      Manifest
}

// Manifest maps original static paths to hashed names.
type Manifest map[string]string

// LoadManifest reads a staticfiles.json manifest.
func LoadManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var document struct {
		Paths Manifest `json:"paths"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if document.Paths == nil {
		document.Paths = Manifest{}
	}
	return document.Paths, nil
}

// URL returns the hashed URL path for name, or name itself when unknown.
func (m Manifest) URL(name string) string {
	clean := strings.TrimPrefix(path.Clean("/"+name), "/")
	if hashed, ok := m[clean]; ok {
		return hashed
	}
	return clean
}

// Collect copies static files into settings.StaticRoot. The first finder that
// provides a path wins; later duplicates are reported and skipped.
func Collect(ctx context.Context, settings *conf.Settings, options Options) (Result, error) {
	var result Result
	if settings == nil {
		return result, fmt.Errorf("staticfiles: settings are required")
	}
	if strings.TrimSpace(settings.StaticRoot) == "" {
		return result, fmt.Errorf("staticfiles: StaticRoot is not configured")
	}
	root, err := filepath.Abs(settings.StaticRoot)
	if err != nil {
		return result, err
	}
	if options.Clear && !options.DryRun {
		if err := os.RemoveAll(root); err != nil {
			return result, fmt.Errorf("staticfiles: clear %s: %w", root, err)
		}
		result.Removed = true
	}
	if !options.DryRun {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return result, fmt.Errorf("staticfiles: create %s: %w", root, err)
		}
	}

	finders := options.Finders
	if len(finders) == 0 {
		finders = DefaultFinders(settings)
	}
	seen := make(map[string]string)
	for _, finder := range finders {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		files, err := finder.List()
		if err != nil {
			return result, fmt.Errorf("staticfiles: list: %w", err)
		}
		for _, relative := range files {
			if ignored(relative, options.Ignore) {
				continue
			}
			clean, err := cleanRelative(relative)
			if err != nil {
				continue
			}
			source, ok := finder.Find(clean)
			if !ok {
				continue
			}
			if previous, duplicate := seen[clean]; duplicate {
				result.Skipped++
				result.Messages = append(result.Messages,
					fmt.Sprintf("Found another file with the destination path %q. It will be ignored since only the first encountered file is collected. If this is not what you want, make sure every static file has a unique path. First found in %s.", clean, previous))
				continue
			}
			seen[clean] = source
			destination := filepath.Join(root, filepath.FromSlash(clean))
			if !within(root, destination) {
				result.Messages = append(result.Messages,
					fmt.Sprintf("Skipping %q: path escapes StaticRoot.", clean))
				result.Skipped++
				continue
			}
			if sameFile(source, destination) {
				continue
			}
			if !options.DryRun {
				if _, statErr := os.Stat(destination); statErr == nil {
					// A file from an earlier copy is replaced only when it
					// comes from the first finder that provides the path.
				}
				if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
					return result, fmt.Errorf("staticfiles: create directory for %s: %w", clean, err)
				}
				if err := copyFile(source, destination); err != nil {
					return result, err
				}
			}
			result.Copied++
			if options.Verbose {
				result.Messages = append(result.Messages, "Copying "+clean)
			}
			if options.Hashed && !options.DryRun {
				hashed, err := hashFile(source)
				if err != nil {
					return result, err
				}
				hashedPath := hashedName(clean, hashed)
				target := filepath.Join(root, filepath.FromSlash(hashedPath))
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					return result, err
				}
				if err := copyFile(source, target); err != nil {
					return result, err
				}
				if result.Manifest == nil {
					result.Manifest = Manifest{}
				}
				result.Manifest[clean] = hashedPath
			}
			if options.Precompress && !options.DryRun && precompressible(clean) {
				if err := gzipFile(source, destination+".gz"); err != nil {
					return result, err
				}
				result.Precompressed++
				if options.Hashed {
					hashedPath := result.Manifest[clean]
					target := filepath.Join(root, filepath.FromSlash(hashedPath))
					if err := gzipFile(source, target+".gz"); err != nil {
						return result, err
					}
					result.Precompressed++
				}
			}
		}
	}
	if options.Hashed && !options.DryRun {
		if result.Manifest == nil {
			result.Manifest = Manifest{}
		}
		name := options.ManifestPath
		if name == "" {
			name = "staticfiles.json"
		}
		manifestPath := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
			return result, err
		}
		data, err := json.MarshalIndent(struct {
			Paths Manifest `json:"paths"`
		}{Paths: result.Manifest}, "", "  ")
		if err != nil {
			return result, err
		}
		if err := os.WriteFile(manifestPath, append(data, '\n'), 0o644); err != nil {
			return result, err
		}
	}
	sort.Strings(result.Messages)
	return result, nil
}

var compressibleStaticExtensions = map[string]bool{
	".css": true, ".js": true, ".mjs": true, ".json": true, ".svg": true,
	".html": true, ".htm": true, ".xml": true, ".txt": true, ".map": true,
	".webmanifest": true, ".ics": true, ".wasm": true, ".csv": true,
}

func precompressible(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return compressibleStaticExtensions[ext]
}

func gzipFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("staticfiles: open %s: %w", source, err)
	}
	defer input.Close()
	temp := destination + ".tmp"
	output, err := os.Create(temp)
	if err != nil {
		return fmt.Errorf("staticfiles: create %s: %w", destination, err)
	}
	writer, err := gzip.NewWriterLevel(output, gzip.BestCompression)
	if err != nil {
		output.Close()
		os.Remove(temp)
		return err
	}
	if _, err := io.Copy(writer, input); err != nil {
		writer.Close()
		output.Close()
		os.Remove(temp)
		return fmt.Errorf("staticfiles: compress %s: %w", source, err)
	}
	if err := writer.Close(); err != nil {
		output.Close()
		os.Remove(temp)
		return err
	}
	if err := output.Close(); err != nil {
		os.Remove(temp)
		return err
	}
	if err := os.Rename(temp, destination); err != nil {
		os.Remove(temp)
		return fmt.Errorf("staticfiles: replace %s: %w", destination, err)
	}
	return nil
}

func hashFile(name string) (string, error) {
	file, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil))[:12], nil
}

func hashedName(name, hash string) string {
	extension := path.Ext(name)
	return strings.TrimSuffix(name, extension) + "." + hash + extension
}

// DefaultFinders returns STATICFILES_DIRS followed by app static directories.
func DefaultFinders(settings *conf.Settings) []Finder {
	var finders []Finder
	if settings != nil && len(settings.StaticFilesDirs) > 0 {
		finders = append(finders, FileSystemFinder{Dirs: append([]string(nil), settings.StaticFilesDirs...)})
	}
	finders = append(finders, AppDirectoriesFinder{Apps: apps.All()})
	return finders
}

// Find returns the first source for name using the default finders.
func Find(settings *conf.Settings, name string) (string, bool) {
	for _, finder := range DefaultFinders(settings) {
		if source, ok := finder.Find(name); ok {
			return source, true
		}
	}
	return "", false
}

// List returns every source path from the default finders, with duplicates.
func List(settings *conf.Settings) ([]string, error) {
	var out []string
	for _, finder := range DefaultFinders(settings) {
		files, err := finder.List()
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	return uniqueSorted(out), nil
}

func listFiles(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("staticfiles: %s is not a directory", root)
	}
	var out []string
	err = filepath.WalkDir(root, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(relative))
		return nil
	})
	return out, err
}

func cleanRelative(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimPrefix(name, "/")
	clean := path.Clean(name)
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", fmt.Errorf("staticfiles: invalid path %q", name)
	}
	return clean, nil
}

func within(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func sameFile(source, destination string) bool {
	sourceInfo, err := os.Stat(source)
	if err != nil {
		return false
	}
	destinationInfo, err := os.Stat(destination)
	if err != nil {
		return false
	}
	return os.SameFile(sourceInfo, destinationInfo)
}

func copyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("staticfiles: open %s: %w", source, err)
	}
	defer input.Close()
	temp := destination + ".tmp"
	output, err := os.Create(temp)
	if err != nil {
		return fmt.Errorf("staticfiles: create %s: %w", destination, err)
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		os.Remove(temp)
		return fmt.Errorf("staticfiles: copy %s: %w", source, err)
	}
	if err := output.Close(); err != nil {
		os.Remove(temp)
		return err
	}
	if err := os.Rename(temp, destination); err != nil {
		os.Remove(temp)
		return fmt.Errorf("staticfiles: replace %s: %w", destination, err)
	}
	return nil
}

func ignored(relative string, patterns []string) bool {
	for _, pattern := range patterns {
		if pattern == "" {
			continue
		}
		if matched, _ := filepath.Match(pattern, filepath.Base(relative)); matched {
			return true
		}
		if matched, _ := filepath.Match(pattern, filepath.ToSlash(relative)); matched {
			return true
		}
	}
	return false
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out
}
