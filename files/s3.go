package files

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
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

	// Now overrides the clock used for signing. It is intended for tests.
	Now func() time.Time
	// PartSize is the multipart chunk size. Zero defaults to 8 MiB.
	PartSize int64
	// MultipartThreshold switches Save to multipart uploads above this size.
	// Zero defaults to 64 MiB; a negative value disables multipart uploads
	// from Save.
	MultipartThreshold int64
}

const (
	defaultS3PartSize             = 8 << 20
	defaultS3MultipartThreshold   = 64 << 20
	presignedMaximumExpirySeconds = 7 * 24 * 60 * 60
)

func (s *S3Storage) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *S3Storage) partSize() int64 {
	if s.PartSize > 0 {
		return s.PartSize
	}
	return defaultS3PartSize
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
	contentType := mime.TypeByExtension(path.Ext(clean))
	size, statErr := temp.Stat()
	threshold := s.MultipartThreshold
	if threshold == 0 {
		threshold = defaultS3MultipartThreshold
	}
	if statErr == nil && threshold > 0 && size.Size() > threshold {
		if _, err := s.uploadMultipart(key, temp, size.Size(), contentType, s.partSize()); err != nil {
			return "", err
		}
		return key, nil
	}
	payloadHash := hex.EncodeToString(hash.Sum(nil))
	request, err := s.request(http.MethodPut, key, payloadHash)
	if err != nil {
		return "", err
	}
	request.Body = temp
	if statErr == nil {
		request.ContentLength = size.Size()
		if size.Size() == 0 {
			// A zero length with a body is sent chunked, which S3 rejects.
			request.Body = http.NoBody
		}
	}
	if contentType != "" {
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
		return strings.TrimSuffix(s.BaseURL, "/") + "/" + awsEscapePath(key)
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

// PresignedURL returns a time-limited signed URL for method (GET, PUT or
// HEAD). Uploads and downloads can use it without exposing the secret key.
func (s *S3Storage) PresignedURL(method, name string, expires time.Duration) (string, error) {
	if s == nil || s.Bucket == "" {
		return "", errors.New("files: S3 bucket is required")
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodGet, http.MethodPut, http.MethodHead:
	default:
		return "", fmt.Errorf("files: unsupported presign method %q", method)
	}
	seconds := int64(expires / time.Second)
	if seconds < 1 || seconds > presignedMaximumExpirySeconds {
		return "", errors.New("files: presigned URL expiry must be between 1 second and 7 days")
	}
	key, err := s.objectKey(name)
	if err != nil {
		return "", err
	}
	target, err := s.objectURL(key)
	if err != nil {
		return "", err
	}
	now := s.now()
	amzDate := now.Format("20060102T150405Z")
	date := now.Format("20060102")
	region := s.Region
	if region == "" {
		region = "us-east-1"
	}
	scope := date + "/" + region + "/s3/aws4_request"
	query := url.Values{}
	query.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	query.Set("X-Amz-Credential", s.AccessKey+"/"+scope)
	query.Set("X-Amz-Date", amzDate)
	query.Set("X-Amz-Expires", strconv.FormatInt(seconds, 10))
	query.Set("X-Amz-SignedHeaders", "host")
	if s.SessionToken != "" {
		query.Set("X-Amz-Security-Token", s.SessionToken)
	}
	canonicalQuery := awsQuery(query)
	canonicalURI := target.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalHeaders := "host:" + target.Host + "\n"
	canonicalRequest := strings.Join([]string{
		method, canonicalURI, canonicalQuery, canonicalHeaders, "host", "UNSIGNED-PAYLOAD",
	}, "\n")
	hashedRequest := sha256Hex([]byte(canonicalRequest))
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hashedRequest
	signingKey := hmacSHA256([]byte("AWS4"+s.SecretKey), []byte(date))
	signingKey = hmacSHA256(signingKey, []byte(region))
	signingKey = hmacSHA256(signingKey, []byte("s3"))
	signingKey = hmacSHA256(signingKey, []byte("aws4_request"))
	signature := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))
	query.Set("X-Amz-Signature", signature)
	target.RawQuery = awsQuery(query)
	return target.String(), nil
}

// UploadMultipart uploads content using the S3 multipart API. partSize zero
// uses PartSize (8 MiB by default). S3 itself requires at least 5 MiB for
// every part except the last; smaller values are useful for testing and
// S3-compatible services.
func (s *S3Storage) UploadMultipart(name string, content io.Reader, partSize int64) (string, error) {
	if content == nil {
		return "", errors.New("files: multipart upload needs content")
	}
	clean, err := CleanName(name)
	if err != nil {
		return "", err
	}
	available, err := s.availableName(clean)
	if err != nil {
		return "", err
	}
	if partSize <= 0 {
		partSize = s.partSize()
	}
	key := s.key(available)
	temp, err := os.CreateTemp("", "foundry-s3-multipart-*")
	if err != nil {
		return "", err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := io.Copy(temp, content); err != nil {
		temp.Close()
		return "", err
	}
	if _, err := temp.Seek(0, io.SeekStart); err != nil {
		temp.Close()
		return "", err
	}
	defer temp.Close()
	size, _ := temp.Stat()
	contentType := mime.TypeByExtension(path.Ext(clean))
	uploadedKey, err := s.uploadMultipart(key, temp, size.Size(), contentType, partSize)
	if err != nil {
		return "", err
	}
	return uploadedKey, nil
}

type initiateMultipartUploadResult struct {
	UploadID string `xml:"UploadId"`
}

type completeMultipartUpload struct {
	XMLName xml.Name        `xml:"CompleteMultipartUpload"`
	Parts   []completedPart `xml:"Part"`
}

type completedPart struct {
	PartNumber int    `xml:"PartNumber"`
	ETag       string `xml:"ETag"`
}

func (s *S3Storage) uploadMultipart(key string, content io.ReadSeeker, size int64, contentType string, partSize int64) (string, error) {
	if partSize <= 0 {
		partSize = s.partSize()
	}
	query := url.Values{"uploads": {""}}
	request, err := s.signedRequest(http.MethodPost, key, query, emptySHA256, nil)
	if err != nil {
		return "", err
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := s.doResponse(request)
	if err != nil {
		return "", err
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	response.Body.Close()
	if err != nil {
		return "", err
	}
	var initiated initiateMultipartUploadResult
	if err := xml.Unmarshal(body, &initiated); err != nil || initiated.UploadID == "" {
		return "", fmt.Errorf("files: S3 initiate multipart upload failed: %s", strings.TrimSpace(string(body)))
	}
	uploadID := initiated.UploadID
	abort := func() {
		abortQuery := url.Values{"uploadId": {uploadID}}
		if abortRequest, err := s.signedRequest(http.MethodDelete, key, abortQuery, emptySHA256, nil); err == nil {
			_, _ = s.doResponse(abortRequest)
		}
	}
	if content == nil {
		abort()
		return "", errors.New("files: multipart upload needs content")
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		abort()
		return "", err
	}
	var parts []completedPart
	buffer := make([]byte, partSize)
	partNumber := 1
	uploaded := int64(0)
	for {
		n, readErr := io.ReadFull(content, buffer)
		if readErr == io.EOF && n == 0 && uploaded > 0 {
			break
		}
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			abort()
			return "", readErr
		}
		if n == 0 && uploaded == 0 {
			// Upload an empty object as a single empty part.
			n = 0
		}
		data := buffer[:n]
		partQuery := url.Values{
			"partNumber": {strconv.Itoa(partNumber)},
			"uploadId":   {uploadID},
		}
		partRequest, err := s.signedRequest(http.MethodPut, key, partQuery, sha256Hex(data), bytes.NewReader(data))
		if err != nil {
			abort()
			return "", err
		}
		partRequest.ContentLength = int64(len(data))
		partResponse, err := s.doResponse(partRequest)
		if err != nil {
			abort()
			return "", err
		}
		etag := partResponse.Header.Get("ETag")
		io.Copy(io.Discard, partResponse.Body)
		partResponse.Body.Close()
		if etag == "" {
			etag = `"` + sha256Hex(data) + `"`
		}
		parts = append(parts, completedPart{PartNumber: partNumber, ETag: etag})
		uploaded += int64(n)
		partNumber++
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF || uploaded >= size {
			if readErr == nil && uploaded < size {
				continue
			}
			break
		}
	}
	payload, err := xml.Marshal(completeMultipartUpload{Parts: parts})
	if err != nil {
		abort()
		return "", err
	}
	completeQuery := url.Values{"uploadId": {uploadID}}
	completeRequest, err := s.signedRequest(http.MethodPost, key, completeQuery, sha256Hex(payload), bytes.NewReader(payload))
	if err != nil {
		abort()
		return "", err
	}
	completeRequest.ContentLength = int64(len(payload))
	completeRequest.Header.Set("Content-Type", "application/xml")
	completeResponse, err := s.doResponse(completeRequest)
	if err != nil {
		abort()
		return "", err
	}
	// S3 may report a failed completion in the body of a 200 response.
	completeBody, err := io.ReadAll(io.LimitReader(completeResponse.Body, 1<<20))
	completeResponse.Body.Close()
	if err == nil {
		var outcome struct{ XMLName xml.Name }
		if xml.Unmarshal(completeBody, &outcome) == nil && outcome.XMLName.Local == "Error" {
			err = fmt.Errorf("files: S3 complete multipart upload failed: %s", strings.TrimSpace(string(completeBody)))
		}
	}
	if err != nil {
		abort()
		return "", err
	}
	return key, nil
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

// taken reports whether key exists. Only a 404 means it is free: treating any
// other failure that way would overwrite the stored object.
func (s *S3Storage) taken(key string) (bool, error) {
	request, err := s.request(http.MethodHead, key, emptySHA256)
	if err != nil {
		return false, err
	}
	response, err := s.client().Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusNotFound:
		return false, nil
	case response.StatusCode >= 200 && response.StatusCode < 300:
		return true, nil
	case response.StatusCode == http.StatusForbidden:
		return false, fmt.Errorf("files: S3 HEAD %q: %s (checking for a free name needs s3:ListBucket)", key, response.Status)
	default:
		return false, fmt.Errorf("files: S3 HEAD %q: %s", key, response.Status)
	}
}

func (s *S3Storage) availableName(name string) (string, error) {
	extension := path.Ext(name)
	base := strings.TrimSuffix(name, extension)
	candidate := name
	for attempt := 0; attempt < 100; attempt++ {
		taken, err := s.taken(s.key(candidate))
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s_%d%s", base, time.Now().UnixNano()+int64(attempt), extension)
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
		base.Path = "/" + strings.TrimPrefix(path.Join(base.Path, s.Bucket, key), "/")
		base.RawPath = awsEscapePath(base.Path)
		return base, nil
	}
	region := s.Region
	if region == "" {
		region = "us-east-1"
	}
	return &url.URL{
		Scheme:  "https",
		Host:    s.Bucket + ".s3." + region + ".amazonaws.com",
		Path:    "/" + key,
		RawPath: awsEscapePath("/" + key),
	}, nil
}

func (s *S3Storage) request(method, key, payloadHash string) (*http.Request, error) {
	return s.signedRequest(method, key, nil, payloadHash, nil)
}

func (s *S3Storage) signedRequest(method, key string, query url.Values, payloadHash string, body io.Reader) (*http.Request, error) {
	target, err := s.objectURL(key)
	if err != nil {
		return nil, err
	}
	if len(query) > 0 {
		target.RawQuery = awsQuery(query)
	}
	request, err := http.NewRequest(method, target.String(), body)
	if err != nil {
		return nil, err
	}
	s.sign(request, payloadHash, s.now())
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
	response, err := s.doResponse(request)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, response.Body)
	return response.Body.Close()
}

func (s *S3Storage) doResponse(request *http.Request) (*http.Response, error) {
	response, err := s.client().Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		return nil, s3Error(request.Method, response)
	}
	return response, nil
}

// awsEscapePath encodes a path as Signature Version 4 requires: everything but
// unreserved characters and the separator, which is stricter than net/url.
func awsEscapePath(value string) string {
	const hexDigits = "0123456789ABCDEF"
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '~', c == '/':
			builder.WriteByte(c)
		default:
			builder.Write([]byte{'%', hexDigits[c>>4], hexDigits[c&15]})
		}
	}
	return builder.String()
}

// awsQuery encodes a query with spaces as %20 rather than "+".
func awsQuery(query url.Values) string {
	return strings.ReplaceAll(query.Encode(), "+", "%20")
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
