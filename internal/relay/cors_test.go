package relay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRelayCORSModelsAndGeneration(t *testing.T) {
	modelsH := ModelsHandler(nil)
	genH := Handler(nil)

	t.Run("models preflight returns 204 with CORS headers and no credentials", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "https://momiao.win/v1/models", nil)
		req.Header.Set("Origin", "http://127.0.0.1:8000")
		req.Header.Set("Access-Control-Request-Method", "GET")
		req.Header.Set("Access-Control-Request-Headers", "authorization, content-type, x-stainless-os, cookie")
		rec := httptest.NewRecorder()
		modelsH.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("Access-Control-Allow-Origin = %q, want *", got)
		}
		if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "" {
			t.Fatalf("unexpected Access-Control-Allow-Credentials = %q", got)
		}
		if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, OPTIONS" {
			t.Fatalf("Access-Control-Allow-Methods = %q, want GET, OPTIONS", got)
		}
		allowHeaders := strings.ToLower(rec.Header().Get("Access-Control-Allow-Headers"))
		for _, want := range []string{"authorization", "content-type", "x-stainless-os"} {
			if !strings.Contains(allowHeaders, want) {
				t.Fatalf("Access-Control-Allow-Headers %q missing %q", allowHeaders, want)
			}
		}
		if strings.Contains(allowHeaders, "cookie") {
			t.Fatalf("Access-Control-Allow-Headers %q must not allow cookie", allowHeaders)
		}
	})

	t.Run("models 401 still includes Access-Control-Allow-Origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "https://momiao.win/v1/models", nil)
		req.Header.Set("Origin", "http://127.0.0.1:8000")
		rec := httptest.NewRecorder()
		modelsH.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("Access-Control-Allow-Origin = %q, want *", got)
		}
	})

	for _, path := range []string{"/v1/chat/completions", "/v1/messages", "/v1/responses"} {
		t.Run("generation preflight "+path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, "https://momiao.win"+path, nil)
			req.Header.Set("Origin", "null")
			req.Header.Set("Access-Control-Request-Method", "POST")
			req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
			rec := httptest.NewRecorder()
			genH.ServeHTTP(rec, req)

			if rec.Code != http.StatusNoContent {
				t.Fatalf("%s status = %d, want 204", path, rec.Code)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
				t.Fatalf("%s Access-Control-Allow-Origin = %q, want *", path, got)
			}
			if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "POST, OPTIONS" {
				t.Fatalf("%s Access-Control-Allow-Methods = %q, want POST, OPTIONS", path, got)
			}
		})
	}

	t.Run("unknown /v1 path stays 404 with CORS header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "https://momiao.win/v1/unknown", nil)
		rec := httptest.NewRecorder()
		genH.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("Access-Control-Allow-Origin = %q, want *", got)
		}
	})

	t.Run("pass_user_id sets X-Momiao-User-ID only when explicitly enabled", func(t *testing.T) {
		reqOff := httptest.NewRequest(http.MethodPost, "http://172.17.0.1:18870/v1/chat/completions", nil)
		attachChannelUserHeader(reqOff, []byte(`{}`), 42)
		if got := reqOff.Header.Get("X-Momiao-User-ID"); got != "" {
			t.Fatalf("unexpected X-Momiao-User-ID when disabled = %q", got)
		}

		reqOn := httptest.NewRequest(http.MethodPost, "http://172.17.0.1:18870/v1/chat/completions", nil)
		attachChannelUserHeader(reqOn, []byte(`{"pass_user_id":true}`), 42)
		if got := reqOn.Header.Get("X-Momiao-User-ID"); got != "42" {
			t.Fatalf("X-Momiao-User-ID = %q, want 42", got)
		}
	})
}
