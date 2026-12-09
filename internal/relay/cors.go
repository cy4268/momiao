package relay

import (
	"net/http"
	"strings"
)

var defaultAllowedHeaders = []string{
	"Authorization",
	"Content-Type",
	"Accept",
	"X-API-Key",
	"Anthropic-Version",
	"Anthropic-Beta",
	"Anthropic-Dangerous-Direct-Browser-Access",
	"OpenAI-Beta",
	"OpenAI-Organization",
	"OpenAI-Project",
	"X-Requested-With",
}

// setRelayCORS sets stateless CORS headers for API-key-authenticated /v1/* routes.
// Credentials (cookies) are intentionally never allowed on cross-origin relay calls.
func setRelayCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After")
}

func handleRelayPreflight(w http.ResponseWriter, r *http.Request, allowMethods string) bool {
	setRelayCORS(w)
	if r.Method != http.MethodOptions {
		return false
	}
	w.Header().Set("Access-Control-Allow-Methods", allowMethods)
	w.Header().Set("Access-Control-Allow-Headers", allowedRequestHeaders(r))
	w.Header().Set("Access-Control-Max-Age", "86400")
	w.Header().Add("Vary", "Access-Control-Request-Headers")
	w.WriteHeader(http.StatusNoContent)
	return true
}

func allowedRequestHeaders(r *http.Request) string {
	out := make([]string, 0, len(defaultAllowedHeaders)+8)
	seen := make(map[string]struct{}, len(defaultAllowedHeaders)+8)
	for _, h := range defaultAllowedHeaders {
		seen[strings.ToLower(h)] = struct{}{}
		out = append(out, h)
	}
	for _, raw := range r.Header.Values("Access-Control-Request-Headers") {
		if len(raw) > 1024 {
			continue
		}
		for _, part := range strings.Split(raw, ",") {
			token := strings.TrimSpace(part)
			if !isSafeHeaderName(token) {
				continue
			}
			lower := strings.ToLower(token)
			if lower == "cookie" || lower == "cookie2" {
				continue
			}
			if _, ok := seen[lower]; ok {
				continue
			}
			seen[lower] = struct{}{}
			out = append(out, token)
			if len(out) >= 48 {
				return strings.Join(out, ", ")
			}
		}
	}
	return strings.Join(out, ", ")
}

func isSafeHeaderName(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isAlpha && !isDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
