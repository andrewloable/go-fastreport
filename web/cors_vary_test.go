package web_test

import (
	"net/http/httptest"
	"testing"

	"github.com/andrewloable/go-fastreport/web"
)

func TestWithCORS_VaryAndCredentials(t *testing.T) {
	two := []string{"https://a.test", "https://b.test"}
	mixed := []string{"https://a.test", "*"}
	for _, tc := range []struct {
		name                      string
		origins                   []string
		creds                     bool
		origin                    string
		wantAllow, wantCred, vary string
	}{
		{"first", two, true, "https://a.test", "https://a.test", "true", "Origin"},
		{"second", two, true, "https://b.test", "https://b.test", "true", "Origin"},
		{"not allowed", two, true, "https://c.test", "", "", "Origin"},
		{"no origin", two, true, "", "", "", "Origin"},
		{"wildcard", []string{"*"}, false, "https://a.test", "*", "", ""},
		{"wildcard+credentials", []string{"*"}, true, "https://a.test", "*", "", ""},
		{"mixed+credentials", mixed, true, "https://a.test", "*", "", ""},
		{"none configured", nil, true, "https://a.test", "", "", ""},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		rec := httptest.NewRecorder()
		web.WithCORS(corsBase(), web.CORSConfig{AllowedOrigins: tc.origins, AllowCredentials: tc.creds}).ServeHTTP(rec, req)
		h := rec.Header()
		if a, c, v := h.Get("Access-Control-Allow-Origin"), h.Get("Access-Control-Allow-Credentials"), h.Get("Vary"); a != tc.wantAllow || c != tc.wantCred || v != tc.vary {
			t.Errorf("%s: allow=%q credentials=%q vary=%q, want %q %q %q", tc.name, a, c, v, tc.wantAllow, tc.wantCred, tc.vary)
		}
	}
}
