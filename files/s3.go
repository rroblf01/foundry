package files

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// HTTPClient is the subset of http.Client used by S3Storage.
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// S3Storage stores files in an S3-compatible bucket. It implements AWS
// Signature Version 4 with the standard library only. Set Endpoint and
// PathStyle for MinIO, Ceph or other S3-compatible services.
type S3Storage struct {
	Bucket       string
	Region       string
	AccessKey    string
	SecretKey    string
	SessionToken string

	// Endpoint overrides the AWS endpoint, for example http://127.0.0.1:9000.
	Endpoint string
	// PathStyle uses Endpoint/Bucket/Key instead of virtual-host buckets.
	PathStyle bool
	// Prefix is prepended to every object key.
	Prefix string
	// BaseURL is returned by URL. When empty, the object URL is used.
	BaseURL string
	Client  HTTPClient
}

// NewS3Storage returns an S3 storage with the given bucket and credentials.
func NewS3Storage(bucket, region, accessKey, secretKey string) *S3Storage {
	return &S3Storage{Bucket: bucket, Region: region, AccessKey: accessKey, SecretKey: secretKey}
}

// Save uploads content and returns the stored key.
func (s *S3Storage) Save(name string, content io.Reader) (string, error) {
	clean, err := CleanName(name)
	if err != nil {
		return "", err
	}
	available, err := s.availableName(clean)
	if err != nil {
		return "", err
	}
	key := s.key(available)
	temp, err := os.CreateTemp("", "foundry-s3-*")
	if err != nil {
		return "", err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(temp, hash), content); err != nil {
		temp.Close()
		return "", err
	}
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		temp.Close()
		return "", err
	}
	defer temp.Close()
	payloadHash := hex.EncodeToString(hash.Sum(nil))
	request, err := s.request(http.MethodPut, key, payloadHash)
	if err != nil {
		return "", err
	}
	request.Body = temp
	if size, err := temp.Stat(); err == nil {
		request.ContentLength = size.Size()
	}
	if contentType := mime.TypeByExtension(path.Ext(clean)); contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	if err := s.do(request); err != nil {
		return "", err
	}
	return key, nil
}

// Open downloads an object.
func (s *S3Storage) Open(name string) (io.ReadCloser, error) {
	key, err := s.objectKey(name)
	if err != nil {
		return nil, err
	}
	request, err := s.request(http.MethodGet, key, emptySHA256)
	if err != nil {
		return nil, err
	}
	response, err := s.client().Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		defer response.Body.Close()
		return nil, s3Error(http.MethodGet, response)
	}
	return response.Body, nil
}

// Delete removes an object.
func (s *S3Storage) Delete(name string) error {
	key, err := s.objectKey(name)
	if err != nil {
		return err
	}
	request, err := s.request(http.MethodDelete, key, emptySHA256)
	if err != nil {
		return err
	}
	return s.do(request)
}

// Exists reports whether an object exists.
func (s *S3Storage) Exists(name string) bool {
	key, err := s.objectKey(name)
	if err != nil {
		return false
	}
	request, err := s.request(http.MethodHead, key, emptySHA256)
	if err != nil {
		return false
	}
	response, err := s.client().Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// URL returns the public or object URL for a key.
func (s *S3Storage) URL(name string) string {
	if name == "" {
		return ""
	}
	key, err := s.objectKey(name)
	if err != nil {
		return ""
	}
	if s.BaseURL != "" {
		return strings.TrimSuffix(s.BaseURL, "/") + "/" + key
	}
	objectURL, err := s.objectURL(key)
	if err != nil {
		return ""
	}
	return objectURL.String()
}

// Path is not meaningful for S3; it returns an error.
func (s *S3Storage) Path(string) (string, error) {
	return "", errors.New("files: S3 storage has no local path")
}

func (s *S3Storage) key(name string) string {
	prefix := strings.Trim(s.Prefix, "/")
	if prefix == "" {
		return name
	}
	return prefix + "/" + name
}

func (s *S3Storage) objectKey(name string) (string, error) {
	return CleanName(name)
}

func (s *S3Storage) availableName(name string) (string, error) {
	if !s.Exists(s.key(name)) {
		return name, nil
	}
	extension := path.Ext(name)
	base := strings.TrimSuffix(name, extension)
	for attempt := 0; attempt < 100; attempt++ {
		candidate := fmt.Sprintf("%s_%d%s", base, time.Now().UnixNano()+int64(attempt), extension)
		if !s.Exists(s.key(candidate)) {
			return candidate, nil
		}
	}
	return "", errors.New("files: could not find an available S3 key")
}

func (s *S3Storage) client() HTTPClient {
	if s.Client != nil {
		return s.Client
	}
	return http.DefaultClient
}

func (s *S3Storage) objectURL(key string) (*url.URL, error) {
	if s.Bucket == "" {
		return nil, errors.New("files: S3 bucket is required")
	}
	if s.Endpoint != "" {
		base, err := url.Parse(strings.TrimSuffix(s.Endpoint, "/"))
		if err != nil {
			return nil, err
		}
		base.Path = path.Join(base.Path, s.Bucket, key)
		base.RawPath = ""
		return base, nil
	}
	region := s.Region
	if region == "" {
		region = "us-east-1"
	}
	return &url.URL{
		Scheme: "https",
		Host:   s.Bucket + ".s3." + region + ".amazonaws.com",
		Path:   "/" + key,
	}, nil
}

func (s *S3Storage) request(method, key, payloadHash string) (*http.Request, error) {
	target, err := s.objectURL(key)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequest(method, target.String(), nil)
	if err != nil {
		return nil, err
	}
	s.sign(request, payloadHash, time.Now().UTC())
	return request, nil
}

func (s *S3Storage) sign(request *http.Request, payloadHash string, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	date := now.Format("20060102")
	request.Header.Set("x-amz-content-sha256", payloadHash)
	request.Header.Set("x-amz-date", amzDate)
	if s.SessionToken != "" {
		request.Header.Set("x-amz-security-token", s.SessionToken)
	}

	headerNames := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	if s.SessionToken != "" {
		headerNames = append(headerNames, "x-amz-security-token")
	}
	sort.Strings(headerNames)
	canonicalHeaders := ""
	for _, name := range headerNames {
		value := request.Header.Get(name)
		if name == "host" {
			value = request.URL.Host
		}
		canonicalHeaders += name + ":" + strings.TrimSpace(value) + "\n"
	}
	signedHeaders := strings.Join(headerNames, ";")
	canonicalURI := request.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalRequest := strings.Join([]string{
		request.Method,
		canonicalURI,
		request.URL.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	region := s.Region
	if region == "" {
		region = "us-east-1"
	}
	scope := date + "/" + region + "/s3/aws4_request"
	hashedRequest := sha256Hex([]byte(canonicalRequest))
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hashedRequest
	signingKey := hmacSHA256([]byte("AWS4"+s.SecretKey), []byte(date))
	signingKey = hmacSHA256(signingKey, []byte(region))
	signingKey = hmacSHA256(signingKey, []byte("s3"))
	signingKey = hmacSHA256(signingKey, []byte("aws4_request"))
	signature := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))
	request.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.AccessKey+"/"+scope+
		", SignedHeaders="+signedHeaders+", Signature="+signature)
}

func (s *S3Storage) do(request *http.Request) error {
	response, err := s.client().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return s3Error(request.Method, response)
	}
	return nil
}

func s3Error(method string, response *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
	return fmt.Errorf("files: S3 %s %s: %s", method, response.Status, strings.TrimSpace(string(body)))
}

func sha256Hex(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key, value []byte) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(value)
	return mac.Sum(nil)
}

const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
