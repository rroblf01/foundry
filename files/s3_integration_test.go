package files

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestS3StorageIntegration(t *testing.T) {
	endpoint := strings.TrimRight(os.Getenv("TEST_S3_ENDPOINT"), "/")
	if endpoint == "" {
		t.Skip("set TEST_S3_ENDPOINT to run S3-compatible integration")
	}
	bucket := os.Getenv("TEST_S3_BUCKET")
	if bucket == "" {
		bucket = "foundry-test"
	}
	region := os.Getenv("TEST_S3_REGION")
	if region == "" {
		region = "us-east-1"
	}
	accessKey := os.Getenv("TEST_S3_ACCESS_KEY")
	if accessKey == "" {
		accessKey = "foo"
	}
	secretKey := os.Getenv("TEST_S3_SECRET_KEY")
	if secretKey == "" {
		secretKey = "bar"
	}
	storage := NewS3Storage(bucket, region, accessKey, secretKey)
	storage.Endpoint = endpoint
	storage.PathStyle = true
	storage.Prefix = "foundry-integration"
	storage.Client = &http.Client{Timeout: 30 * time.Second}

	content := []byte("hello from Foundry over real S3-compatible storage")
	key, err := storage.Save("docs/report.txt", bytes.NewReader(content))
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if !strings.HasSuffix(key, "docs/report.txt") {
		t.Fatalf("saved key = %q", key)
	}
	defer storage.Delete(key)
	if !storage.Exists(key) {
		t.Fatal("Exists returned false after Save")
	}
	reader, err := storage.Open(key)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	downloaded, err := io.ReadAll(reader)
	reader.Close()
	if err != nil || !bytes.Equal(downloaded, content) {
		t.Fatalf("downloaded = %q, err=%v", downloaded, err)
	}
	objectURL := storage.URL(key)
	if !strings.Contains(objectURL, bucket) || !strings.Contains(objectURL, key) {
		t.Fatalf("object URL = %q", objectURL)
	}

	presigned, err := storage.PresignedURL(http.MethodGet, key, time.Minute)
	if err != nil {
		t.Fatalf("presign GET: %v", err)
	}
	response, err := http.Get(presigned)
	if err != nil {
		t.Fatalf("GET presigned: %v", err)
	}
	presignedBody, readErr := io.ReadAll(response.Body)
	response.Body.Close()
	if readErr != nil || response.StatusCode != http.StatusOK || !bytes.Equal(presignedBody, content) {
		t.Fatalf("presigned GET status=%d body=%q err=%v", response.StatusCode, presignedBody, readErr)
	}
	putURL, err := storage.PresignedURL(http.MethodPut, "presigned/upload.txt", time.Minute)
	if err != nil {
		t.Fatalf("presign PUT: %v", err)
	}
	putRequest, err := http.NewRequest(http.MethodPut, putURL, strings.NewReader("presigned upload"))
	if err != nil {
		t.Fatal(err)
	}
	putResponse, err := storage.Client.Do(putRequest)
	if err != nil {
		t.Fatalf("PUT presigned: %v", err)
	}
	putResponse.Body.Close()
	if putResponse.StatusCode < 200 || putResponse.StatusCode >= 300 {
		t.Fatalf("presigned PUT status = %d", putResponse.StatusCode)
	}
	defer storage.Delete("presigned/upload.txt")
	uploadReader, err := storage.Open("presigned/upload.txt")
	if err != nil {
		t.Fatalf("open presigned object: %v", err)
	}
	uploadData, _ := io.ReadAll(uploadReader)
	uploadReader.Close()
	if string(uploadData) != "presigned upload" {
		t.Fatalf("presigned upload content = %q", uploadData)
	}

	partSize := int64(5 << 20)
	largeContent := bytes.Repeat([]byte("0123456789abcdef"), int((partSize+1024)/16)+1)[:partSize+1024]
	multipartKey, err := storage.UploadMultipart("media/large.bin", bytes.NewReader(largeContent), partSize)
	if err != nil {
		t.Fatalf("UploadMultipart: %v", err)
	}
	defer storage.Delete(multipartKey)
	multipartReader, err := storage.Open(multipartKey)
	if err != nil {
		t.Fatalf("open multipart object: %v", err)
	}
	multipartData, err := io.ReadAll(multipartReader)
	multipartReader.Close()
	if err != nil || !bytes.Equal(multipartData, largeContent) {
		t.Fatalf("multipart content length=%d want=%d err=%v", len(multipartData), len(largeContent), err)
	}

	if err := storage.Delete(key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if storage.Exists(key) {
		t.Fatal("Exists returned true after Delete")
	}
}
