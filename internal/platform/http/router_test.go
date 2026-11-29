package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthzReturnsOK(t *testing.T) {
	router := NewBaseRouter()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if recorder.Body.String() != `{"code":"ok","data":{"status":"ok"},"error":null,"message":"ok"}` {
		t.Fatalf("body = %q, want health JSON", recorder.Body.String())
	}
}

func TestTestRoutesOnlyEnabledOutsideProduction(t *testing.T) {
	for _, env := range []string{"production", "PRODUCTION", " prod ", "Production"} {
		if testRoutesEnabled(env) {
			t.Fatalf("test routes must be disabled for APP_ENV=%q", env)
		}
	}
	for _, env := range []string{"", "local", "development", "test", "staging"} {
		if !testRoutesEnabled(env) {
			t.Fatalf("test routes should be enabled for APP_ENV=%q", env)
		}
	}
}
