package web

import (
	"bytes"
	"encoding/base64"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func app() fstest.MapFS {
	return fstest.MapFS{
		"standin.html":              {Data: []byte("stand-in")},
		"app/index.html":            {Data: []byte(`<app-root ngCspNonce="CSP_NONCE_PLACEHOLDER"></app-root>`)},
		"app/main-AB12CD34.js":      {Data: []byte("console.log(1)")},
		"app/favicon.svg":           {Data: []byte("<svg/>")},
		"app/media/icons-AB12.woff": {Data: []byte("font")},
	}
}

func get(t *testing.T, h http.Handler, method, target string) (*http.Response, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, target, nil))
	res := w.Result()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(body)
}

func TestPaths(t *testing.T) {
	h := newHandler(app())
	for _, c := range []struct {
		path     string
		status   int
		contains string
		cache    string
	}{
		{"/", 200, "<app-root", "no-store"},
		{"/index.html", 200, "<app-root", "no-store"},
		{"/board", 200, "<app-root", "no-store"},
		{"/items/GravionLabs/my.repo/170", 200, "<app-root", "no-store"},
		{"/main-AB12CD34.js", 200, "console.log", "public, max-age=31536000, immutable"},
		{"/favicon.svg", 200, "<svg/>", "no-cache"},
		{"/media/icons-AB12.woff", 200, "font", "no-cache"},
		{"/missing.js", 404, "not found", ""},
		{"/media/missing.woff2", 404, "not found", ""},
		{"/../standin.html", 404, "not found", ""},
		{"/api", 404, "not found", ""},
		{"/api/state", 404, "not found", ""},
	} {
		res, body := get(t, h, http.MethodGet, c.path)
		if res.StatusCode != c.status || !strings.Contains(body, c.contains) {
			t.Errorf("GET %s = %d %q, want %d with %q", c.path, res.StatusCode, body, c.status, c.contains)
		}
		if got := res.Header.Get("Cache-Control"); got != c.cache {
			t.Errorf("GET %s: Cache-Control = %q, want %q", c.path, got, c.cache)
		}
	}
}

func TestMethods(t *testing.T) {
	h := newHandler(app())
	if res, body := get(t, h, http.MethodHead, "/"); res.StatusCode != 200 || body != "" {
		t.Errorf("HEAD / = %d %q", res.StatusCode, body)
	}
	if res, _ := get(t, h, http.MethodPost, "/"); res.StatusCode != 405 {
		t.Errorf("POST / = %d, want 405", res.StatusCode)
	}
}

func TestContentSecurityPolicy(t *testing.T) {
	h := newHandler(app())
	nonceOf := regexp.MustCompile(`style-src 'self' 'nonce-([A-Z0-9]+)';`)
	seen := map[string]bool{}
	for _, path := range []string{"/", "/", "/main-AB12CD34.js", "/missing.js"} {
		res, body := get(t, h, http.MethodGet, path)
		policy := res.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "script-src 'self';", "frame-ancestors 'none'"} {
			if !strings.Contains(policy, want) {
				t.Errorf("GET %s: policy %q lacks %q", path, policy, want)
			}
		}
		if strings.Contains(policy, "unsafe-") {
			t.Errorf("GET %s: policy %q allows unsafe sources", path, policy)
		}
		if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("GET %s: X-Content-Type-Options = %q", path, got)
		}
		m := nonceOf.FindStringSubmatch(policy)
		if m == nil {
			t.Fatalf("GET %s: no nonce in %q", path, policy)
		}
		if seen[m[1]] {
			t.Errorf("GET %s: the nonce was used before", path)
		}
		seen[m[1]] = true
		if path == "/" && !strings.Contains(body, `ngCspNonce="`+m[1]+`"`) {
			t.Errorf("GET /: the page %q does not carry the nonce of its policy", body)
		}
	}
}

func TestWithoutTheAppTheStartPageSaysSo(t *testing.T) {
	// The committed stand-in, as a binary built without Node.js has it.
	data, err := fs.ReadFile(embedded, "static/standin.html")
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(fstest.MapFS{"standin.html": {Data: data}})
	for _, path := range []string{"/", "/board"} {
		res, body := get(t, h, http.MethodGet, path)
		if res.StatusCode != 200 || !strings.Contains(body, "The web app is missing") {
			t.Errorf("GET %s = %d %q", path, res.StatusCode, body)
		}
	}
	if res, _ := get(t, h, http.MethodGet, "/main.js"); res.StatusCode != 404 {
		t.Errorf("GET /main.js = %d, want 404", res.StatusCode)
	}
}

// The source of the start page has the placeholder the handler replaces.
func TestIndexHasThePlaceholder(t *testing.T) {
	data, err := os.ReadFile("../../web/src/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `ngCspNonce="`+noncePlaceholder+`"`) {
		t.Errorf("web/src/index.html lacks ngCspNonce=%q", noncePlaceholder)
	}
}

// icon is the drawing of the site; the app has a copy of it.
func icon(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../site/public/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTheAppHasTheIconOfTheSite(t *testing.T) {
	data, err := os.ReadFile("../../web/public/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, icon(t)) {
		t.Error("web/public/favicon.svg differs from site/public/favicon.svg: copy the file of the site")
	}
}

// The stand-in carries the icon in itself, so the browser asks no server for it.
func TestTheStandInHasTheIcon(t *testing.T) {
	data, err := fs.ReadFile(embedded, "static/standin.html")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`<link rel="icon" type="image/svg\+xml" href="data:image/svg\+xml;base64,([^"]+)"`).FindSubmatch(data)
	if m == nil {
		t.Fatal("standin.html has no icon link with a data: URL")
	}
	got, err := base64.StdEncoding.DecodeString(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, icon(t)) {
		t.Error("the icon of standin.html differs from site/public/favicon.svg")
	}
}
