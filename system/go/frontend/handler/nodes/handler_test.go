package nodes

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"go.uber.org/mock/gomock"
	"go.uber.org/zap"

	"weather-station/common/auth/basic"
	commonDB "weather-station/common/database"
	"weather-station/common/mocks"
	"weather-station/frontend/controller/nodeadmin"
	database "weather-station/frontend/gateway/database"
	protodatabasev1 "weather-station/gen/go/weather/database/v1"
)

var csrfTokenPattern = regexp.MustCompile(`csrf_token" value="([^"]+)"`)

// fetchCSRF performs a GET and returns the CSRF cookie and the token embedded
// in the rendered delete forms, mirroring a fresh page load.
func fetchCSRF(t *testing.T, handler *Handler) (string, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/nodes", nil)
	req.SetBasicAuth("admin", "password")

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("preflight GET status = %d, want 200", rec.Code)
	}
	cookie := ""
	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookieName {
			cookie = c.Value
		}
	}
	match := csrfTokenPattern.FindStringSubmatch(rec.Body.String())
	if cookie == "" || len(match) != 2 {
		t.Fatalf("preflight GET did not set CSRF cookie and token, body %q", rec.Body.String())
	}
	return cookie, match[1]
}

// newTestHandler builds a Handler wired to mocked gateway clients.
func newTestHandler(t *testing.T, nodeClient *mocks.MockNodeDatabaseServiceClient) *Handler {
	t.Helper()
	gw, err := database.New(database.GatewayParams{
		Logger:     zap.NewNop(),
		Config:     commonDB.Config{Address: "127.0.0.1:8090"},
		NodeClient: nodeClient,
	})
	if err != nil {
		t.Fatalf("database.New() error = %v", err)
	}
	controller, err := nodeadmin.New(nodeadmin.ControllerParams{
		Logger:   zap.NewNop(),
		Database: gw,
	})
	if err != nil {
		t.Fatalf("nodeadmin.New() error = %v", err)
	}
	handler, err := New(HandlerParams{
		Logger:     zap.NewNop(),
		Controller: controller,
		Auth:       basic.NewAuthenticator(basic.Config{Username: "admin", Password: "password"}),
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return handler
}

func TestHandlerServeHTTP(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		form       url.Values
		omitAuth   bool
		withCSRF   bool
		setup      func(client *mocks.MockNodeDatabaseServiceClient)
		wantStatus int
		wantBody   string
	}{
		{
			name:       "unauthorized without credentials",
			method:     http.MethodGet,
			omitAuth:   true,
			setup:      func(client *mocks.MockNodeDatabaseServiceClient) {},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:   "GET renders registered nodes",
			method: http.MethodGet,
			setup: func(client *mocks.MockNodeDatabaseServiceClient) {
				client.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-alpha", LocationName: "Hilltop", Latitude: 45.0, Longitude: 7.0, ElevationM: 300},
						},
					}, nil)
			},
			wantStatus: http.StatusOK,
			wantBody:   "station-alpha",
		},
		{
			name:   "POST create saves node and renders page",
			method: http.MethodPost,
			form: url.Values{
				"action":        {"create"},
				"node_id":       {"station-new"},
				"location_name": {"Roof"},
				"latitude":      {"45.1"},
				"longitude":     {"7.7"},
				"elevation_m":   {"250"},
			},
			withCSRF: true,
			setup: func(client *mocks.MockNodeDatabaseServiceClient) {
				client.EXPECT().
					CreateNode(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.CreateNodeResponse{}, nil)
				client.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil).
					Times(2)
			},
			wantStatus: http.StatusOK,
			wantBody:   "Saved node",
		},
		{
			name:     "POST delete removes node after CSRF confirmation",
			method:   http.MethodPost,
			form:     url.Values{"action": {"delete"}},
			withCSRF: true,
			setup: func(client *mocks.MockNodeDatabaseServiceClient) {
				client.EXPECT().
					DeleteNode(gomock.Any(), &protodatabasev1.DeleteNodeRequest{NodeId: "station-alpha"}).
					Return(&protodatabasev1.DeleteNodeResponse{}, nil)
				client.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{
						Nodes: []*protodatabasev1.NodeCoordinates{
							{NodeId: "station-alpha"},
						},
					}, nil).
					Times(2)
			},
			wantStatus: http.StatusOK,
			wantBody:   "Deleted node",
		},
		{
			name:   "POST delete without CSRF token is refused",
			method: http.MethodPost,
			form: url.Values{
				"action":  {"delete"},
				"node_id": {"station-alpha"},
			},
			setup:      func(client *mocks.MockNodeDatabaseServiceClient) {},
			wantStatus: http.StatusForbidden,
		},
		{
			name:   "POST create without CSRF token is refused",
			method: http.MethodPost,
			form: url.Values{
				"action":      {"create"},
				"node_id":     {"station-new"},
				"latitude":    {"45.1"},
				"longitude":   {"7.7"},
				"elevation_m": {"250"},
			},
			setup:      func(client *mocks.MockNodeDatabaseServiceClient) {},
			wantStatus: http.StatusForbidden,
		},
		{
			name:   "POST unknown action returns 400",
			method: http.MethodPost,
			form: url.Values{
				"action": {"invalid"},
			},
			withCSRF: true,
			setup: func(client *mocks.MockNodeDatabaseServiceClient) {
				client.EXPECT().
					ListNodeCoordinates(gomock.Any(), gomock.Any()).
					Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil)
			},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "DELETE method returns 405",
			method:     http.MethodDelete,
			setup:      func(client *mocks.MockNodeDatabaseServiceClient) {},
			wantStatus: http.StatusMethodNotAllowed,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
			tc.setup(nodeClient)

			handler := newTestHandler(t, nodeClient)

			var bodyReader *strings.Reader
			csrfCookie := ""
			switch {
			case tc.withCSRF:
				cookie, token := fetchCSRF(t, handler)
				csrfCookie = cookie
				if tc.form.Get("action") == "delete" {
					tc.form.Set("node_id", "station-alpha")
				}
				tc.form.Set("csrf_token", token)
				bodyReader = strings.NewReader(tc.form.Encode())
			case tc.form != nil:
				bodyReader = strings.NewReader(tc.form.Encode())
			default:
				bodyReader = strings.NewReader("")
			}

			req := httptest.NewRequest(tc.method, "/nodes", bodyReader)
			if tc.form != nil {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			if !tc.omitAuth {
				req.SetBasicAuth("admin", "password")
			}
			if tc.withCSRF {
				//nolint:gosec // Test cookie mirrors the plain-HTTP deployment.
				req.AddCookie(&http.Cookie{Name: csrfCookieName, Value: csrfCookie})
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantBody != "" && !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("body %q does not contain %q", rec.Body.String(), tc.wantBody)
			}
		})
	}
}

func TestGETReusesExistingCSRFCookie(t *testing.T) {
	ctrl := gomock.NewController(t)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil).
		AnyTimes()
	handler := newTestHandler(t, nodeClient)

	// The first GET establishes a cookie and token pair.
	cookie, token := fetchCSRF(t, handler)

	// A second GET with the same cookie must reuse the token instead of
	// rotating it, so concurrent tabs keep working.
	req := httptest.NewRequest(http.MethodGet, "/nodes", nil)
	req.SetBasicAuth("admin", "password")
	req.AddCookie(&http.Cookie{Name: csrfCookieName, Value: cookie, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
	match := csrfTokenPattern.FindStringSubmatch(rec.Body.String())
	if len(match) != 2 || match[1] != token {
		t.Fatalf("reused page token = %v, want the existing cookie token %q", match, token)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookieName {
			t.Fatalf("GET re-issued the CSRF cookie, want the existing one reused")
		}
	}

	// A malformed cookie token must be replaced with a fresh one.
	req = httptest.NewRequest(http.MethodGet, "/nodes", nil)
	req.SetBasicAuth("admin", "password")
	req.AddCookie(&http.Cookie{Name: csrfCookieName, Value: "not-a-valid-token", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", rec.Code)
	}
	replaced := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookieName && c.Value != "not-a-valid-token" && validCSRFToken(c.Value) {
			replaced = true
		}
	}
	if !replaced {
		t.Fatal("GET with a malformed cookie did not issue a fresh CSRF token")
	}
}

func TestPOSTRotatesCSRFCookie(t *testing.T) {
	ctrl := gomock.NewController(t)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
	nodeClient.EXPECT().
		CreateNode(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.CreateNodeResponse{}, nil)
	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil).
		AnyTimes()
	handler := newTestHandler(t, nodeClient)

	// Establish a cookie through this handler instance, then POST with it.
	cookie, token := fetchCSRF(t, handler)
	form := url.Values{
		"action":      {"create"},
		"node_id":     {"station-new"},
		"latitude":    {"45.1"},
		"longitude":   {"7.7"},
		"elevation_m": {"250"},
		"csrf_token":  {token},
	}
	req := httptest.NewRequest(http.MethodPost, "/nodes", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("admin", "password")
	req.AddCookie(&http.Cookie{Name: csrfCookieName, Value: cookie, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("POST status = %d, want 200", rec.Code)
	}
	rotated := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookieName && c.Value != cookie {
			rotated = true
		}
	}
	if !rotated {
		t.Fatal("POST did not rotate the CSRF cookie")
	}
}

func TestPOSTIgnoresCSRFTokenFromQueryString(t *testing.T) {
	ctrl := gomock.NewController(t)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil).
		AnyTimes()
	handler := newTestHandler(t, nodeClient)

	cookie, token := fetchCSRF(t, handler)

	form := url.Values{"action": {"delete"}, "node_id": {"station-alpha"}}
	req := httptest.NewRequest(http.MethodPost, "/nodes?csrf_token="+url.QueryEscape(token), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("admin", "password")
	req.AddCookie(&http.Cookie{Name: csrfCookieName, Value: cookie, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST status = %d, want 403 for a query-string token", rec.Code)
	}
}

func TestCSRFCookieSecureFlag(t *testing.T) {
	ctrl := gomock.NewController(t)
	nodeClient := mocks.NewMockNodeDatabaseServiceClient(ctrl)
	nodeClient.EXPECT().
		ListNodeCoordinates(gomock.Any(), gomock.Any()).
		Return(&protodatabasev1.ListNodeCoordinatesResponse{}, nil).
		AnyTimes()
	handler := newTestHandler(t, nodeClient)

	testCases := []struct {
		name       string
		forwarded  string
		wantSecure bool
	}{
		{"plain HTTP LAN deployment", "", false},
		{"HTTP behind an HTTPS proxy", "https", true},
		{"HTTP behind a proxy with odd casing", "HTTPS", true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/nodes", nil)
			req.SetBasicAuth("admin", "password")
			if testCase.forwarded != "" {
				req.Header.Set("X-Forwarded-Proto", testCase.forwarded)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET status = %d, want 200", rec.Code)
			}
			for _, c := range rec.Result().Cookies() {
				if c.Name == csrfCookieName && c.Secure != testCase.wantSecure {
					t.Fatalf("CSRF cookie Secure = %v, want %v", c.Secure, testCase.wantSecure)
				}
			}
		})
	}
}
