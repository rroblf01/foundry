// Package files implements uploaded files and storage backends, the
// counterpart of django.core.files.
package files

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// UploadedFile is a file received from a form.
type UploadedFile struct {
	// Filename is the client-provided name.
	Filename string

	// ContentType is the MIME type reported by the client.
	ContentType string

	// Size is the number of bytes in the file.
	Size int64

	content  []byte
	offset   int64
	file     *os.File
	tempPath string
}

// NewUploadedFile builds an UploadedFile from memory.
func NewUploadedFile(filename, contentType string, content []byte) *UploadedFile {
	return &UploadedFile{
		Filename:    filepath.Base(filename),
		ContentType: contentType,
		Size:        int64(len(content)),
		content:     append([]byte(nil), content...),
	}
}

const multipartMemoryThreshold = 1 << 20

// FromMultipart reads a multipart file header. Small uploads stay in memory;
// larger ones are streamed to a temporary file that Close removes.
func FromMultipart(header *multipart.FileHeader) (*UploadedFile, error) {
	if header == nil {
		return nil, errors.New("files: nil multipart header")
	}
	source, err := header.Open()
	if err != nil {
		return nil, fmt.Errorf("files: open upload %q: %w", header.Filename, err)
	}
	defer source.Close()
	if header.Size > multipartMemoryThreshold {
		return FromReaderStream(header.Filename, header.Header.Get("Content-Type"), source, 64<<20)
	}
	content, err := io.ReadAll(io.LimitReader(source, (64<<20)+1))
	if err != nil {
		return nil, fmt.Errorf("files: read upload %q: %w", header.Filename, err)
	}
	if len(content) > 64<<20 {
		return nil, errors.New("files: uploaded file exceeds the 64 MiB limit")
	}
	contentType := header.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(content)
	}
	return &UploadedFile{
		Filename:    filepath.Base(header.Filename),
		ContentType: contentType,
		Size:        int64(len(content)),
		content:     content,
	}, nil
}

// Read implements io.Reader.
func (f *UploadedFile) Read(p []byte) (int, error) {
	if f.file != nil {
		n, err := f.file.Read(p)
		f.offset += int64(n)
		return n, err
	}
	if f.offset >= int64(len(f.content)) {
		return 0, io.EOF
	}
	n := copy(p, f.content[f.offset:])
	f.offset += int64(n)
	return n, nil
}

// Seek implements io.Seeker.
func (f *UploadedFile) Seek(offset int64, whence int) (int64, error) {
	if f.file != nil {
		target, err := f.file.Seek(offset, whence)
		if err == nil {
			f.offset = target
		}
		return target, err
	}
	var target int64
	switch whence {
	case io.SeekStart:
		target = offset
	case io.SeekCurrent:
		target = f.offset + offset
	case io.SeekEnd:
		target = int64(len(f.content)) + offset
	default:
		return 0, errors.New("files: invalid seek whence")
	}
	if target < 0 {
		return 0, errors.New("files: negative seek offset")
	}
	f.offset = target
	return target, nil
}

// Bytes returns a copy of the content.
func (f *UploadedFile) Bytes() []byte {
	if f.file == nil {
		return append([]byte(nil), f.content...)
	}
	if _, err := f.file.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	data, err := io.ReadAll(f.file)
	f.offset = 0
	if err != nil {
		return nil
	}
	return data
}

// Close releases any temporary file backing the upload.
func (f *UploadedFile) Close() error {
	if f.file != nil {
		err := f.file.Close()
		f.file = nil
		if f.tempPath != "" {
			_ = os.Remove(f.tempPath)
			f.tempPath = ""
		}
		return err
	}
	return nil
}

// Save writes the file to storage under name and returns the stored name.
func (f *UploadedFile) Save(storage Storage, name string) (string, error) {
	if storage == nil {
		return "", errors.New("files: no storage configured")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if f.file != nil {
		return storage.Save(name, f.file)
	}
	return storage.Save(name, bytes.NewReader(f.content))
}

type countingReader struct {
	reader io.Reader
	count  int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.count += int64(n)
	return n, err
}

// FromReaderStream copies source into a temporary file and returns an
// UploadedFile backed by it. The caller must call Close to remove the file.
func FromReaderStream(filename, contentType string, source io.Reader, maxSize int64) (*UploadedFile, error) {
	if source == nil {
		return nil, errors.New("files: no upload source")
	}
	if maxSize <= 0 {
		maxSize = 64 << 20
	}
	file, err := os.CreateTemp("", "foundry-upload-*")
	if err != nil {
		return nil, fmt.Errorf("files: create upload temp file: %w", err)
	}
	cleanup := func() {
		file.Close()
		os.Remove(file.Name())
	}
	counter := &countingReader{reader: source}
	if _, err := io.Copy(file, io.LimitReader(counter, maxSize+1)); err != nil {
		cleanup()
		return nil, fmt.Errorf("files: write upload %q: %w", filename, err)
	}
	if counter.count > maxSize {
		cleanup()
		return nil, fmt.Errorf("files: upload %q exceeds %d bytes", filename, maxSize)
	}
	if contentType == "" {
		if _, err := file.Seek(0, io.SeekStart); err == nil {
			head := make([]byte, 512)
			n, _ := io.ReadFull(file, head)
			contentType = http.DetectContentType(head[:n])
		}
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, err
	}
	return &UploadedFile{
		Filename:    filepath.Base(filename),
		ContentType: contentType,
		Size:        counter.count,
		file:        file,
		tempPath:    file.Name(),
	}, nil
}

// FromPartStream copies a multipart part into a temporary file.
func FromPartStream(part *multipart.Part, maxSize int64) (*UploadedFile, error) {
	if part == nil {
		return nil, errors.New("files: nil multipart part")
	}
	return FromReaderStream(part.FileName(), part.Header.Get("Content-Type"), part, maxSize)
}

// StreamToStorage copies source directly into storage under name without
// buffering it in memory. It returns the stored name and the number of bytes
// written.
func StreamToStorage(storage Storage, name string, source io.Reader) (string, int64, error) {
	if storage == nil {
		return "", 0, errors.New("files: no storage configured")
	}
	if source == nil {
		return "", 0, errors.New("files: no upload source")
	}
	counter := &countingReader{reader: source}
	stored, err := storage.Save(name, counter)
	if err != nil {
		return "", 0, err
	}
	return stored, counter.count, nil
}

// StreamMultipart copies a multipart upload directly into storage without
// buffering it in memory. It is intended for large uploads and custom views
// that do not need the in-memory UploadedFile API.
func StreamMultipart(header *multipart.FileHeader, storage Storage, name string) (string, int64, error) {
	if header == nil {
		return "", 0, errors.New("files: nil multipart header")
	}
	source, err := header.Open()
	if err != nil {
		return "", 0, fmt.Errorf("files: open upload %q: %w", header.Filename, err)
	}
	defer source.Close()
	return StreamToStorage(storage, name, source)
}

// IsImage reports whether content is a PNG, JPEG or GIF image.
func IsImage(content []byte) bool {
	_, format, err := imageConfig(content)
	return err == nil && format != ""
}

// Storage stores and retrieves files by name.
type Storage interface {
	Save(name string, content io.Reader) (string, error)
	Open(name string) (io.ReadCloser, error)
	Delete(name string) error
	Exists(name string) bool
	URL(name string) string
}

// FileSystemStorage stores files under Location and serves them under BaseURL.
type FileSystemStorage struct {
	Location string
	BaseURL  string
	Mode     os.FileMode
}

// NewFileSystemStorage returns a filesystem storage.
func NewFileSystemStorage(location, baseURL string) *FileSystemStorage {
	return &FileSystemStorage{Location: location, BaseURL: baseURL, Mode: 0o644}
}

// Save implements Storage.
func (s *FileSystemStorage) Save(name string, content io.Reader) (string, error) {
	clean, err := CleanName(name)
	if err != nil {
		return "", err
	}
	if s.Location == "" {
		return "", errors.New("files: storage Location is required")
	}
	available, target, file, err := s.create(clean)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(file, content); err != nil {
		file.Close()
		_ = os.Remove(target)
		return "", fmt.Errorf("files: write %q: %w", available, err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(target)
		return "", err
	}
	return available, nil
}

// Open implements Storage.
func (s *FileSystemStorage) Open(name string) (io.ReadCloser, error) {
	target, err := s.Path(name)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(target)
	if err != nil {
		return nil, err
	}
	return file, nil
}

// Delete implements Storage. Deleting a missing file is not an error.
func (s *FileSystemStorage) Delete(name string) error {
	target, err := s.Path(name)
	if err != nil {
		return err
	}
	err = os.Remove(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Exists implements Storage.
func (s *FileSystemStorage) Exists(name string) bool {
	target, err := s.Path(name)
	if err != nil {
		return false
	}
	info, err := os.Stat(target)
	return err == nil && !info.IsDir()
}

// URL implements Storage.
func (s *FileSystemStorage) URL(name string) string {
	if name == "" {
		return ""
	}
	name = escapeName(name)
	if s.BaseURL == "" {
		return "/" + name
	}
	return strings.TrimSuffix(s.BaseURL, "/") + "/" + name
}

// Path resolves a storage name inside Location, rejecting traversal.
func (s *FileSystemStorage) Path(name string) (string, error) {
	clean, err := CleanName(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.Location, filepath.FromSlash(clean)), nil
}

func (s *FileSystemStorage) fileMode() os.FileMode {
	if s.Mode == 0 {
		return 0o644
	}
	return s.Mode
}

// create opens a new file under name, or under a suffixed variant when the
// name is taken, including by a concurrent writer.
func (s *FileSystemStorage) create(name string) (string, string, *os.File, error) {
	extension := path.Ext(name)
	base := strings.TrimSuffix(name, extension)
	for attempt := 0; attempt < 100; attempt++ {
		candidate := name
		if attempt > 0 || s.Exists(name) {
			candidate = fmt.Sprintf("%s_%d%s", base, time.Now().UnixNano()+int64(attempt), extension)
		}
		target, err := s.Path(candidate)
		if err != nil {
			return "", "", nil, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", "", nil, fmt.Errorf("files: create directory: %w", err)
		}
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, s.fileMode())
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", "", nil, fmt.Errorf("files: create %q: %w", candidate, err)
		}
		return candidate, target, file, nil
	}
	return "", "", nil, errors.New("files: could not find an available name")
}

// escapeName percent-encodes a storage name for use as a URL path.
func escapeName(name string) string {
	return (&url.URL{Path: strings.TrimPrefix(path.Clean("/"+name), "/")}).EscapedPath()
}

// InMemoryStorage keeps files in memory. It is useful for tests.
type InMemoryStorage struct {
	BaseURL string

	mu    sync.Mutex
	files map[string][]byte
}

// NewInMemoryStorage returns an empty in-memory storage.
func NewInMemoryStorage() *InMemoryStorage {
	return &InMemoryStorage{files: make(map[string][]byte)}
}

// Save implements Storage.
func (s *InMemoryStorage) Save(name string, content io.Reader) (string, error) {
	clean, err := CleanName(name)
	if err != nil {
		return "", err
	}
	data, err := io.ReadAll(content)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files == nil {
		s.files = make(map[string][]byte)
	}
	available := clean
	extension := path.Ext(clean)
	base := strings.TrimSuffix(clean, extension)
	for attempt := 0; ; attempt++ {
		if _, taken := s.files[available]; !taken {
			break
		}
		available = fmt.Sprintf("%s_%d%s", base, time.Now().UnixNano()+int64(attempt), extension)
	}
	s.files[available] = append([]byte(nil), data...)
	return available, nil
}

// Open implements Storage.
func (s *InMemoryStorage) Open(name string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean, err := CleanName(name)
	if err != nil {
		return nil, err
	}
	data, ok := s.files[clean]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(append([]byte(nil), data...))), nil
}

// Delete implements Storage.
func (s *InMemoryStorage) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean, err := CleanName(name)
	if err != nil {
		return err
	}
	delete(s.files, clean)
	return nil
}

// Exists implements Storage.
func (s *InMemoryStorage) Exists(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean, err := CleanName(name)
	if err != nil {
		return false
	}
	_, ok := s.files[clean]
	return ok
}

// URL implements Storage.
func (s *InMemoryStorage) URL(name string) string {
	if name == "" {
		return ""
	}
	if s.BaseURL == "" {
		return "/" + escapeName(name)
	}
	return strings.TrimSuffix(s.BaseURL, "/") + "/" + escapeName(name)
}

// CleanName normalizes a storage name and rejects traversal.
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimPrefix(name, "/")
	clean := path.Clean(name)
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return "", fmt.Errorf("files: invalid storage name %q", name)
	}
	return clean, nil
}

// DefaultStorage is used by forms when no explicit storage is configured. It
// writes under media/ in the working directory and serves files from /media/.
var DefaultStorage Storage = NewFileSystemStorage("media", "/media/")
