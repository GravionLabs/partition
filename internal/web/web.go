// Package web serves the web app of the dispatcher (web/, ADR 0007) from the
// binary.
//
// The files of static/ are embedded. The build of web/ writes the app to
// static/app/, which is not committed: a binary built without it serves
// static/standin.html, which says that the app is missing. So the Go code
// builds and tests without Node.js.
package web

import (
	"bytes"
	"crypto/rand"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

//go:embed all:static
var embedded embed.FS

const (
	appIndex = "app/index.html"
	standin  = "standin.html"
)

// noncePlaceholder stands in web/src/index.html where Angular reads the nonce
// of the styles it adds while it runs.
const noncePlaceholder = "CSP_NONCE_PLACEHOLDER"

// hashed matches a file name with the hash of its content, as the build writes
// them; such a file never changes.
var hashed = regexp.MustCompile(`-[A-Z0-9]{8}\.[a-z0-9]+$`)

// Handler serves the embedded app. The app may connect to its own origin and
// to the origins of connect.
func Handler(connect ...string) http.Handler {
	static, err := fs.Sub(embedded, "static")
	if err != nil {
		panic(err) // the directory is embedded
	}
	return newHandler(static, connect...)
}

// Built reports whether the app is part of this binary.
func Built() bool {
	_, err := fs.Stat(embedded, "static/"+appIndex)
	return err == nil
}

// newHandler serves the app in app/ of static, or the stand-in without it. A
// path without a file extension is a page of the app, so that a reload gives
// the app; an unknown file and every path under /api/ is 404.
func newHandler(static fs.FS, connect ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce := rand.Text()
		h := w.Header()
		h.Set("Content-Security-Policy", Policy(nonce, connect...))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "api" || strings.HasPrefix(name, "api/") {
			http.NotFound(w, r)
			return
		}
		if name != "" && name != "index.html" {
			if data, err := fs.ReadFile(static, "app/"+name); err == nil {
				cache := "no-cache"
				if hashed.MatchString(name) {
					cache = "public, max-age=31536000, immutable"
				}
				h.Set("Cache-Control", cache)
				http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		page(w, r, static, nonce)
	})
}

// page writes the start page with the nonce of this response.
func page(w http.ResponseWriter, r *http.Request, static fs.FS, nonce string) {
	data, err := fs.ReadFile(static, appIndex)
	if err != nil {
		data, err = fs.ReadFile(static, standin)
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	data = bytes.ReplaceAll(data, []byte(noncePlaceholder), []byte(nonce))
	// The nonce is new for every response: the page must not be kept.
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(data))
}

// Policy is the content security policy of every answer of the web listener. It
// allows only what the binary serves itself and connections to the origins of
// connect: no inline script, no frame around a page, and a style element only
// with the nonce. The icons of helix-ui are data: images.
func Policy(nonce string, connect ...string) string {
	return "default-src 'none'; " +
		"script-src 'self'; " +
		"style-src 'self' 'nonce-" + nonce + "'; " +
		"img-src 'self' data:; " +
		"font-src 'self'; " +
		"connect-src " + strings.Join(append([]string{"'self'"}, connect...), " ") + "; " +
		"base-uri 'self'; " +
		"form-action 'none'; " +
		"frame-ancestors 'none'"
}
