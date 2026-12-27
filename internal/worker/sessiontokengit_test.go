package worker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// loginServer is an HTTPS host that asks for a password and then answers with
// status. It keeps every login that came with one.
func loginServer(t *testing.T, status int) (url string, logins func() []string) {
	t.Helper()
	var mu sync.Mutex
	var all []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, _ := r.BasicAuth()
		answer := http.StatusUnauthorized
		if password != "" {
			mu.Lock()
			all = append(all, user+":"+password)
			mu.Unlock()
			answer = status
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="t"`)
		w.WriteHeader(answer)
	}))
	t.Cleanup(server.Close)
	t.Setenv("GH_HOST", strings.TrimPrefix(server.URL, "https://"))
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	return server.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(all)
	}
}

// onlyTheToken runs git ls-remote for each URL with the environment of a job and
// checks that the token is the one login the server saw.
func onlyTheToken(t *testing.T, f *fixture, logins func() []string, urls ...string) {
	t.Helper()
	c, err := f.worker.repos.credential("owner/repo", protocol.SessionToken{Token: jobToken, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	defer f.worker.repos.drop(c)
	for _, url := range urls {
		before := len(logins())
		cmd := exec.CommandContext(context.Background(), "git", "ls-remote", url)
		cmd.Dir = t.TempDir()
		cmd.Env = c.apply(os.Environ())
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Errorf("%s: no refusal", url)
		}
		got := logins()[before:]
		if len(got) == 0 || slices.ContainsFunc(got, func(l string) bool { return l != tokenUser+":"+jobToken }) {
			t.Errorf("%s: logins %v\n%s", url, got, out)
		}
	}
}

func TestTheNetrcOfThePersonIsNotUsed(t *testing.T) {
	for name, status := range map[string]int{"refused": http.StatusUnauthorized, "forbidden": http.StatusForbidden} {
		t.Run(name, func(t *testing.T) {
			f, _ := tokenFixture(t)
			server, logins := loginServer(t, status)
			home := t.TempDir()
			t.Setenv("HOME", home)
			netrc := "machine 127.0.0.1 login person password netrc-password\n"
			if err := os.WriteFile(filepath.Join(home, ".netrc"), []byte(netrc), 0o600); err != nil {
				t.Fatal(err)
			}
			host := strings.TrimPrefix(server, "https://")
			onlyTheToken(t, f, logins, server+"/other/repo", server+"/owner/repo",
				"http://"+host+"/other/repo", "http://"+host+"/owner/repo",
				"https://person@"+host+"/other/repo", "https://person@"+host+"/owner/repo",
				"http://person@"+host+"/other/repo")
		})
	}
}

func TestARewriteOfThePersonToALoginIsNotUsed(t *testing.T) {
	f, _ := tokenFixture(t)
	server, logins := loginServer(t, http.StatusForbidden)
	host := strings.TrimPrefix(server, "https://")
	withLogin := "https://person:person-pat@" + host + "/"
	// The last one is longer than the rewrite of the job for the host.
	config := "[url \"" + withLogin + "\"]\n\tinsteadOf = " + server + "/\n\tinsteadOf = git@" + host + ":\n" +
		"[url \"" + withLogin + "org/\"]\n\tinsteadOf = " + server + "/org/\n"
	path := os.Getenv("GIT_CONFIG_GLOBAL")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	onlyTheToken(t, f, logins, server+"/other/repo", server+"/org/module", "git@"+host+":other/repo")
}

func TestNetrcLogins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	netrc := "machine other.example login no password p\n" +
		"machine GitHub.com\n  login first@example.com\n  password login\n" +
		"machine github.com login \"second\" password p\ndefault login anyone password p\n"
	if err := os.WriteFile(filepath.Join(home, ".netrc"), []byte(netrc), 0o600); err != nil {
		t.Fatal(err)
	}
	got := netrcLogins("github.com:443")
	if want := []string{"first@example.com", "second", "anyone"}; !slices.Equal(got, want) {
		t.Errorf("logins %v, want %v", got, want)
	}
	rewrites := rewritesFor("github.com", "owner/repo", got, nil)
	for _, from := range []string{"https://first@example.com@github.com/", "https://first%40example.com@github.com/"} {
		if !slices.ContainsFunc(rewrites, func(w rewrite) bool { return w.from == from }) {
			t.Errorf("no rewrite of %s", from)
		}
	}
}
