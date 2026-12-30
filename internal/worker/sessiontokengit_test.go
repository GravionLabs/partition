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
	"sync/atomic"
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

func TestTheNetrcIsNotUsedForAUsualSpellingOfTheHost(t *testing.T) {
	f, _ := tokenFixture(t)
	server, logins := loginServer(t, http.StatusForbidden)
	address, port, _ := strings.Cut(strings.TrimPrefix(server, "https://"), ":")
	t.Setenv("GH_HOST", "github.com:"+port)
	// The name leads to the server of the test, never to GitHub.
	config := "[http]\n\tcurloptResolve = github.com:" + port + ":" + address + "\n"
	if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	netrc := "# GitHub login\nmachine github.com login person password netrc-password\n" +
		"machine github.com login \"two words\" password netrc-password\n"
	if err := os.WriteFile(filepath.Join(home, ".netrc"), []byte(netrc), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"github.com:" + port, "GitHub.com:" + port} {
		onlyTheToken(t, f, logins, "https://"+host+"/other/repo", "https://"+host+"/owner/repo",
			"http://"+host+"/other/repo", "https://person@"+host+"/other/repo",
			"https://two%20words@"+host+"/other/repo")
	}
}

// No rewrite matches GITHUB.COM, so git connects with the URL as it is.
func TestTheNetrcIsNotUsedForAnUnusualSpellingOfTheHost(t *testing.T) {
	netrcFor := func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		netrc := "machine github.com login person password netrc-password\n"
		if err := os.WriteFile(filepath.Join(home, ".netrc"), []byte(netrc), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	resolve := func(t *testing.T, address string) (host string) {
		name, port, _ := strings.Cut(address, ":")
		t.Setenv("GH_HOST", "github.com:"+port)
		config := "[http]\n\tcurloptResolve = github.com:" + port + ":" + name + "\n"
		if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		return "GITHUB.COM:" + port
	}
	t.Run("https", func(t *testing.T) {
		f, _ := tokenFixture(t)
		server, logins := loginServer(t, http.StatusForbidden)
		host := resolve(t, strings.TrimPrefix(server, "https://"))
		netrcFor(t)
		onlyTheToken(t, f, logins, "https://"+host+"/other/repo", "https://person@"+host+"/other/repo")
	})
	t.Run("http", func(t *testing.T) {
		f, _ := tokenFixture(t)
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusForbidden)
		}))
		defer server.Close()
		host := resolve(t, strings.TrimPrefix(server.URL, "http://"))
		netrcFor(t)
		c, err := f.worker.repos.credential("owner/repo", protocol.SessionToken{Token: jobToken, ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		defer f.worker.repos.drop(c)
		for _, url := range []string{"http://" + host + "/other/repo", "http://person@" + host + "/other/repo"} {
			cmd := exec.CommandContext(context.Background(), "git", "ls-remote", url)
			cmd.Dir = t.TempDir()
			cmd.Env = c.apply(os.Environ())
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "quit") || requests.Load() != 0 {
				t.Errorf("%s: %d requests, error %v\n%s", url, requests.Load(), err, out)
			}
		}
	})
}

func TestNoEntryOfTheNetrcGivesAPassword(t *testing.T) {
	for name, entry := range map[string]string{
		"user of the token": "machine 127.0.0.1 login x-access-token password netrc-password\n",
		"no login":          "machine 127.0.0.1 password netrc-password\n",
		"default":           "default login person password netrc-password\n",
		"default, no login": "default password netrc-password\n",
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := tokenFixture(t)
			server, logins := loginServer(t, http.StatusUnauthorized)
			home := t.TempDir()
			t.Setenv("HOME", home)
			if err := os.WriteFile(filepath.Join(home, ".netrc"), []byte(entry), 0o600); err != nil {
				t.Fatal(err)
			}
			host := strings.TrimPrefix(server, "https://")
			onlyTheToken(t, f, logins, server+"/owner/repo", server+"/other/repo", "https://nobody@"+host+"/other/repo")
		})
	}
}

func TestSpellings(t *testing.T) {
	for host, want := range map[string][]string{
		"github.com":         {"github.com", "GitHub.com"},
		"GitHub.com":         {"GitHub.com", "github.com"},
		"github.com:443":     {"github.com:443", "GitHub.com:443"},
		"github.com.example": {"github.com.example"},
		"Git.Example":        {"Git.Example", "git.example"},
	} {
		if got := spellings(host); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", host, got, want)
		}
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

func TestLoginsInNetrc(t *testing.T) {
	const entry = "machine github.com login person password pw\n"
	for name, test := range map[string]struct {
		netrc string
		want  []string
	}{
		"comment that ends in a keyword": {"# GitHub login\n" + entry, []string{"person"}},
		"indented comment":               {" \t# the password\n" + entry, []string{"person"}},
		"entry in a comment":             {"#" + entry, nil},
		"hash in a value":                {"machine github.com password #a login #b\n", []string{"#b"}},
		"macro that ends in a keyword":   {"macdef init\ncd login\n\n" + entry, []string{"person"}},
		"keywords in upper case":         {strings.ToUpper(entry), []string{"PERSON"}},
		"quoted login with a space":      {`machine github.com login "a \"b\" \\c" password "x login y"`, []string{`a "b" \c`}},
		"no login":                       {"machine github.com password pw\n", nil},
		"no value":                       {"machine github.com login", nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := loginsIn(netrcWords(test.netrc), "github.com"); !slices.Equal(got, test.want) {
				t.Errorf("logins %q, want %q", got, test.want)
			}
		})
	}
}

func TestNetrcLogins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	netrc := "# GitHub login\nmachine other.example login no password p\n" +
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
