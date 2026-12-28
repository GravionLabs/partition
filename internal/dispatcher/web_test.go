package dispatcher

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/web"
)

// The embedded files, with the app when the binary has it and with the
// stand-in when not.
func TestWebHandlerServesTheEmbeddedFiles(t *testing.T) {
	t.Parallel()
	s, err := New(Options{Store: &store.Store{}})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.WebHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	want := "The web app is missing"
	if web.Built() {
		want = "<app-root"
	}
	for _, path := range []string{"/", "/board"} {
		w := get(path)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("GET %s = %d %q, want %q", path, w.Code, w.Body, want)
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s: no content security policy", path)
		}
	}
	if w := get("/missing.js"); w.Code != http.StatusNotFound {
		t.Errorf("GET /missing.js = %d, want 404", w.Code)
	}
	if !web.Built() {
		return
	}
	files := regexp.MustCompile(`(?:src|href)="([^"/]+\.(?:js|css|svg))"`).FindAllStringSubmatch(get("/").Body.String(), -1)
	if len(files) < 3 {
		t.Fatalf("the start page names %d files", len(files))
	}
	for _, f := range files {
		if w := get("/" + f[1]); w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Errorf("GET /%s = %d", f[1], w.Code)
		}
	}
}

// The worker listener does not serve the app (ADR 0007).
func TestWorkerListenerHasNoWebApp(t *testing.T) {
	t.Parallel()
	s, err := New(Options{Store: &store.Store{}})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("GET / on the worker listener = %d, want 404", w.Code)
	}
}
