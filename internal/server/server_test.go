package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveAddr(t *testing.T) {
	cases := []struct{ flag, port, want string }{
		{"", "", "127.0.0.1:8080"},
		{"", "10000", "0.0.0.0:10000"},
		{"127.0.0.1:9000", "10000", "127.0.0.1:9000"},
	}
	for _, c := range cases {
		if got := ResolveAddr(c.flag, c.port); got != c.want {
			t.Errorf("ResolveAddr(%q,%q)=%q want %q", c.flag, c.port, got, c.want)
		}
	}
}

func TestHealthAndHome(t *testing.T) {
	h := Handler()
	for path, want := range map[string]string{"/health": "ok", "/": "<html"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusOK || !strings.Contains(strings.ToLower(w.Body.String()), want) {
			t.Errorf("%s: code %d body %.40q", path, w.Code, w.Body.String())
		}
	}
}
