package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIPath_WhenTrailingSlash_ExpectRouteMatch(t *testing.T) {
	server, client := newTestServer(t)
	response, payload := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/setup/status/", nil, false)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("带尾斜杠的接口路径应命中路由，实际 %d，响应 %s", response.StatusCode, payload)
	}
}

func TestNormalizeAPIPath_WhenNotAPI_ExpectUnchanged(t *testing.T) {
	captured := ""
	handler := normalizeAPIPath(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = r.URL.Path
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/dashboard/", nil))
	if captured != "/dashboard/" {
		t.Fatalf("页面路径不应被改写，实际 %s", captured)
	}
}

func TestNormalizeAPIPath_WhenTrailingSlash_ExpectTrimmed(t *testing.T) {
	captured := ""
	handler := normalizeAPIPath(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = r.URL.Path
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/auth/me/", nil))
	if captured != "/api/v1/auth/me" {
		t.Fatalf("接口尾斜杠应被移除，实际 %s", captured)
	}
}
