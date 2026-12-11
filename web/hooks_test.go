package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHooksRequestShortCircuitAndResponse(t *testing.T) {
	handlerCalled := false
	hooks := Hooks{
		Request: func(r *http.Request) *HookResponse {
			r.Header.Set("X-Seen", "request")
			response := NewHookResponse()
			response.Header().Set("X-Short", "yes")
			response.WriteHeader(http.StatusAccepted)
			response.Write([]byte("short"))
			return response
		},
		Response: func(r *http.Request, response *HookResponse) {
			response.Header().Set("X-Response", r.Header.Get("X-Seen"))
			response.Body.WriteString("+hook")
		},
	}
	recorder := httptest.NewRecorder()
	hooks.Process(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		handlerCalled = true
	})).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if handlerCalled {
		t.Fatal("handler ran after a short-circuit")
	}
	if recorder.Code != http.StatusAccepted || recorder.Body.String() != "short+hook" {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("X-Short") != "yes" || recorder.Header().Get("X-Response") != "request" {
		t.Fatalf("headers = %v", recorder.Header())
	}
}

func TestHooksResponseCanModify(t *testing.T) {
	hooks := Hooks{Response: func(_ *http.Request, response *HookResponse) {
		if response.Status != http.StatusCreated {
			t.Errorf("hook saw status %d", response.Status)
		}
		if response.Body.String() != "created" {
			t.Errorf("hook saw body %q", response.Body.String())
		}
		response.Status = http.StatusTeapot
		response.Header().Set("X-Modified", "yes")
		response.Body.WriteString("-modified")
	}}
	recorder := httptest.NewRecorder()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Original", "yes")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte("created"))
	})
	hooks.Process(handler).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusTeapot || recorder.Body.String() != "created-modified" {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("X-Original") != "yes" || recorder.Header().Get("X-Modified") != "yes" {
		t.Fatalf("headers = %v", recorder.Header())
	}
}

func TestHooksException(t *testing.T) {
	hooks := Hooks{Exception: func(_ *http.Request, value any) *HookResponse {
		response := NewHookResponse()
		response.WriteHeader(http.StatusInternalServerError)
		fmt.Fprintf(response, "handled: %v", value)
		return response
	}}
	recorder := httptest.NewRecorder()
	handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})
	hooks.Process(handler).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusInternalServerError || !strings.Contains(recorder.Body.String(), "handled: boom") {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestHooksExceptionUnhandledPanics(t *testing.T) {
	for _, hooks := range []Hooks{
		{},
		{Exception: func(*http.Request, any) *HookResponse { return nil }},
	} {
		func() {
			defer func() {
				if recovered := recover(); recovered != "boom" {
					t.Errorf("panic = %v", recovered)
				}
			}()
			hooks.Process(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				panic("boom")
			})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
		}()
	}
}

func TestHooksPassThroughAndDefaultStatus(t *testing.T) {
	recorder := httptest.NewRecorder()
	Hooks{}.Process(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok"))
	})).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "ok" {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestHooksProcessView(t *testing.T) {
	var order []string
	router := Patterns(Path("/items/<int:id>/", func(w http.ResponseWriter, r *Request) {
		order = append(order, "handler")
		fmt.Fprintf(w, "id=%s", r.Param("id"))
	}, "item"))
	outer := Hooks{View: func(request *http.Request, info ViewInfo) *HookResponse {
		order = append(order, "outer")
		if info.Params["id"] != "7" {
			t.Errorf("params = %v", info.Params)
		}
		if info.Route == nil || info.Route.Name != "item" {
			t.Errorf("route = %+v", info.Route)
		}
		if info.Handler == nil {
			t.Error("handler is nil")
		}
		return nil
	}}
	inner := Hooks{View: func(*http.Request, ViewInfo) *HookResponse {
		order = append(order, "inner")
		return nil
	}}
	recorder := httptest.NewRecorder()
	outer.Process(inner.Process(router)).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/items/7/", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "id=7" {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
	if strings.Join(order, ",") != "outer,inner,handler" {
		t.Fatalf("order = %v", order)
	}
}

func TestHooksProcessViewShortCircuit(t *testing.T) {
	handlerCalled := false
	hooks := Hooks{
		View: func(*http.Request, ViewInfo) *HookResponse {
			response := NewHookResponse()
			response.WriteHeader(http.StatusForbidden)
			response.Write([]byte("blocked"))
			return response
		},
		Response: func(_ *http.Request, response *HookResponse) {
			response.Header().Set("X-Hook", "response")
		},
	}
	router := Patterns(Path("/", func(http.ResponseWriter, *Request) { handlerCalled = true }))
	recorder := httptest.NewRecorder()
	hooks.Process(router).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if handlerCalled {
		t.Fatal("view ran after process_view short-circuit")
	}
	if recorder.Code != http.StatusForbidden || recorder.Body.String() != "blocked" {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("X-Hook") != "response" {
		t.Fatalf("response hook did not run: %v", recorder.Header())
	}
}

func TestHooksStreamingBypassesBuffer(t *testing.T) {
	responseCalled := false
	hooks := Hooks{
		Streaming: true,
		Response: func(*http.Request, *HookResponse) {
			responseCalled = true
		},
	}
	router := Patterns(Path("/", func(w http.ResponseWriter, r *Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("streaming handler has no Flusher")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("one"))
		flusher.Flush()
		w.Write([]byte("two"))
	}))
	recorder := httptest.NewRecorder()
	hooks.Process(router).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if responseCalled {
		t.Error("response hook ran for a streaming response")
	}
	if recorder.Body.String() != "onetwo" {
		t.Fatalf("body = %q", recorder.Body.String())
	}
	if !recorder.Flushed {
		t.Fatal("flush was not forwarded")
	}
}

func TestHooksStreamingAutoDetectsEvents(t *testing.T) {
	router := Patterns(Path("/", func(w http.ResponseWriter, r *Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("streaming handler has no Flusher")
			return
		}
		w.Write([]byte("event"))
		flusher.Flush()
	}))
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Accept", "text/event-stream")
	recorder := httptest.NewRecorder()
	Hooks{}.Process(router).ServeHTTP(recorder, request)
	if recorder.Body.String() != "event" || !recorder.Flushed {
		t.Fatalf("response = %q flushed=%v", recorder.Body.String(), recorder.Flushed)
	}
}

func TestHooksStreamingException(t *testing.T) {
	hooks := Hooks{
		Streaming: true,
		Exception: func(*http.Request, any) *HookResponse {
			response := NewHookResponse()
			response.WriteHeader(http.StatusBadGateway)
			response.Write([]byte("handled"))
			return response
		},
	}
	recorder := httptest.NewRecorder()
	hooks.Process(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("stream boom")
	})).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if recorder.Code != http.StatusBadGateway || recorder.Body.String() != "handled" {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestIsStreamingRequestUpgrade(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	if !IsStreamingRequest(request) {
		t.Fatal("upgrade request not detected as streaming")
	}
	if IsStreamingRequest(httptest.NewRequest(http.MethodGet, "/", nil)) {
		t.Fatal("plain request detected as streaming")
	}
}
