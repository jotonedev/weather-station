package status

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"

	"weather-station/common/auth/basic"
	commonhttp "weather-station/common/server/http"
	controllerstatus "weather-station/data-ingest/controller/status"
)

func newTestHandler(t *testing.T, store *controllerstatus.Store) *Handler {
	t.Helper()
	controller, err := controllerstatus.New(controllerstatus.ControllerParams{Store: store})
	if err != nil {
		t.Fatalf("controllerstatus.New() unexpected error = %v", err)
	}
	auth := basic.NewAuthenticator(basic.Config{
		Username: "testuser",
		Password: "testpassword",
	})
	handler, err := New(HandlerParams{
		Logger:     zap.NewNop(),
		Controller: controller,
		Auth:       auth,
	})
	if err != nil {
		t.Fatalf("New() unexpected error = %v", err)
	}
	return handler
}

func TestHandlerServeHTTP(t *testing.T) {
	testCases := []struct {
		name           string
		method         string
		body           string
		omitAuth       bool
		wantStatusCode int
	}{
		{
			name:           "success on valid heartbeat json",
			method:         http.MethodPost,
			body:           `{"node_id":"station-alpha","boot_count":12,"reset_reason":4,"radio_resyncs":1,"frames_invalid":0,"frames_missed":2,"dropped":0,"buffer_dropped":3,"last_http_code":200}`,
			wantStatusCode: http.StatusOK,
		},
		{
			name:           "unauthorized when basic auth is missing",
			method:         http.MethodPost,
			body:           `{"node_id":"station-alpha"}`,
			omitAuth:       true,
			wantStatusCode: http.StatusUnauthorized,
		},
		{
			name:           "method not allowed for GET request",
			method:         http.MethodGet,
			body:           `{"node_id":"station-alpha"}`,
			wantStatusCode: http.StatusMethodNotAllowed,
		},
		{
			name:           "bad request on malformed json",
			method:         http.MethodPost,
			body:           `{not-valid-json`,
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name:           "request entity too large on oversized body",
			method:         http.MethodPost,
			body:           fmt.Sprintf(`{"node_id":"station-alpha","padding":%q}`, strings.Repeat("a", 70*1024)),
			wantStatusCode: http.StatusRequestEntityTooLarge,
		},
		{
			name:           "bad request on empty body",
			method:         http.MethodPost,
			body:           ``,
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name:           "bad request on missing node_id",
			method:         http.MethodPost,
			body:           `{"boot_count":12}`,
			wantStatusCode: http.StatusBadRequest,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := controllerstatus.NewStore()
			handler := newTestHandler(t, store)
			request := httptest.NewRequest(testCase.method, "/status", bytes.NewBufferString(testCase.body))
			if !testCase.omitAuth {
				request.SetBasicAuth("testuser", "testpassword")
			}
			recorder := httptest.NewRecorder()

			commonhttp.NewHTTPMux([]commonhttp.Route{handler}).ServeHTTP(recorder, request)

			if recorder.Code != testCase.wantStatusCode {
				t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, testCase.wantStatusCode)
			}
		})
	}
}

func TestHandlerStoresHeartbeatFields(t *testing.T) {
	store := controllerstatus.NewStore()
	handler := newTestHandler(t, store)

	request := httptest.NewRequest(http.MethodPost, "/status",
		bytes.NewBufferString(`{"node_id":"station-alpha","boot_count":12,"reset_reason":4,"radio_resyncs":1,"frames_invalid":0,"frames_missed":2,"dropped":0,"buffer_dropped":3,"last_http_code":200}`))
	request.SetBasicAuth("testuser", "testpassword")
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("ServeHTTP() status = %d, want %d", recorder.Code, http.StatusOK)
	}

	snapshot := store.Snapshot()
	if len(snapshot) != 1 {
		t.Fatalf("Snapshot() length = %d, want 1", len(snapshot))
	}
	heartbeat := snapshot[0]
	if heartbeat.NodeID != "station-alpha" {
		t.Fatalf("stored NodeID = %q, want station-alpha", heartbeat.NodeID)
	}
	if heartbeat.BootCount == nil || *heartbeat.BootCount != 12 {
		t.Fatalf("stored BootCount = %v, want 12", heartbeat.BootCount)
	}
	if heartbeat.RadioResyncs == nil || *heartbeat.RadioResyncs != 1 {
		t.Fatalf("stored RadioResyncs = %v, want 1", heartbeat.RadioResyncs)
	}
	if heartbeat.LastHTTPCode == nil || *heartbeat.LastHTTPCode != 200 {
		t.Fatalf("stored LastHTTPCode = %v, want 200", heartbeat.LastHTTPCode)
	}
}
