package testclient

import (
	"bytes"
	"io"
	"net/http/httptest"
)

type recorder struct {
	*httptest.ResponseRecorder
}

func newRecorder() *recorder {
	return &recorder{ResponseRecorder: httptest.NewRecorder()}
}

func (r *recorder) response() *Response {
	response := r.Result()
	data, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	response.Body = io.NopCloser(bytes.NewReader(data))
	return &Response{Response: response, Body: data}
}
