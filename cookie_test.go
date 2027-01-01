package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// TestCookieFlags checks that every cookie is HttpOnly and SameSite=Lax, and Secure exactly when
// the browser came over HTTPS: directly, or through a TLS proxy that sets X-Forwarded-Proto.
func TestCookieFlags(t *testing.T) {
	s, err := openStore(filepath.Join(t.TempDir(), "t.db"), assets)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.db.Close() })
	a := &App{store: s}

	cases := []struct {
		name  string
		https bool
		setup func(*http.Request)
	}{
		{"plain HTTP", false, func(*http.Request) {}},
		{"TLS proxy", true, func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") }},
		{"direct TLS", true, func(r *http.Request) { r.TLS = &tls.ConnectionState{} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			check := func(what string, handle func(http.ResponseWriter, *http.Request), r *http.Request, name string) {
				t.Helper()
				c.setup(r)
				w := httptest.NewRecorder()
				handle(w, r)
				var got *http.Cookie
				for _, ck := range w.Result().Cookies() {
					if ck.Name == name {
						got = ck
					}
				}
				switch {
				case got == nil:
					t.Fatalf("%s: no %s cookie", what, name)
				case !got.HttpOnly:
					t.Errorf("%s: cookie %s is not HttpOnly", what, name)
				case got.Secure != c.https:
					t.Errorf("%s: cookie %s Secure = %v, want %v", what, name, got.Secure, c.https)
				case got.SameSite != http.SameSiteLaxMode:
					t.Errorf("%s: cookie %s SameSite = %v, want Lax", what, name, got.SameSite)
				}
			}

			check("login", a.startSession, httptest.NewRequest(http.MethodPost, "/login", nil), sessionCookie)
			check("logout", a.logout, httptest.NewRequest(http.MethodPost, "/logout", nil), sessionCookie)
			lang := httptest.NewRequest(http.MethodPost, "/lang", strings.NewReader("lang=nl"))
			lang.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			check("language", a.setLang, lang, "lang")
		})
	}
}
