package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// appFake is GitHub with an app on several installations, two entries a page.
type appFake struct {
	t      *testing.T
	server *httptest.Server

	mu       sync.Mutex
	installs []string
	repos    map[int][]m
	// refuse answers a request URI with 500.
	refuse map[string]bool
	// hang holds a request of this path until the client gives up.
	hang   string
	bodies []string
}

func newAppFake(t *testing.T) *appFake {
	f := &appFake{t: t, repos: map[int][]m{}, refuse: map[string]bool{}}
	f.server = httptest.NewServer(f)
	t.Cleanup(f.server.Close)
	return f
}

// install adds the installation with the next id.
func (f *appFake) install(account, selection string, repos ...m) {
	f.installs = append(f.installs, account+" "+selection)
	f.repos[len(f.installs)] = repos
}

func appRepo(name, branch string, archived bool) m {
	return m{"full_name": name, "default_branch": branch, "archived": archived}
}

// page writes the items of the asked page and links the next one.
func (f *appFake) page(w http.ResponseWriter, r *http.Request, items []m, wrap func([]m) any) {
	n := 1
	fmt.Sscan(r.URL.Query().Get("page"), &n)
	from, to := min((n-1)*2, len(items)), min(n*2, len(items))
	if to < len(items) {
		w.Header().Set("Link", fmt.Sprintf(`<%s%s?page=%d>; rel="next"`, f.server.URL, r.URL.Path, n+1))
	}
	w.Header().Set("ETag", `"same"`)
	_ = json.NewEncoder(w).Encode(wrap(items[from:to]))
}

func (f *appFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	hang := f.hang != "" && r.URL.Path == f.hang
	f.mu.Unlock()
	if hang {
		<-r.Context().Done()
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse[r.URL.RequestURI()] {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	auth := r.Header.Get("Authorization")
	var id int
	switch {
	case r.URL.Path == "/installation/repositories":
		if _, err := fmt.Sscanf(auth, "Bearer ghs_%d", &id); err != nil {
			f.t.Errorf("repositories read without the token of an installation")
		}
		if r.Header.Get("If-None-Match") != "" {
			f.t.Error("the list was asked with an ETag of a cache")
		}
		f.page(w, r, f.repos[id], func(page []m) any { return m{"total_count": len(f.repos[id]), "repositories": page} })
	case strings.HasPrefix(auth, "Bearer ghs_"):
		f.t.Errorf("%s was asked with an installation token", r.URL.Path)
	case r.URL.Path == "/app":
		fmt.Fprint(w, `{"html_url":"https://github.example/apps/mine"}`)
	case r.URL.Path == "/app/installations":
		var all []m
		for i, v := range f.installs {
			account, selection, _ := strings.Cut(v, " ")
			all = append(all, m{"id": i + 1, "account": m{"login": account}, "repository_selection": selection,
				"html_url": fmt.Sprintf("https://github.example/installations/%d", i+1)})
		}
		f.page(w, r, all, func(page []m) any { return page })
	default:
		if _, err := fmt.Sscanf(r.URL.Path, "/app/installations/%d/access_tokens", &id); err != nil || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		f.bodies = append(f.bodies, string(body))
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"token":"ghs_%d","expires_at":"2030-01-01T00:00:00Z"}`, id)
	}
}

func (f *appFake) client(log io.Writer) *Client {
	f.t.Helper()
	c, err := NewClient(ClientOptions{AppID: "1", Key: testKey(), APIURL: f.server.URL,
		Logger: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

func names(list protocol.ReachableRepositories) string {
	var out []string
	for _, r := range list.Repositories {
		out = append(out, r.Repo)
	}
	return strings.Join(out, " ")
}

func TestTheRepositoriesOfAllInstallationsAreListed(t *testing.T) {
	f := newAppFake(t)
	f.install("acme", "selected", appRepo("acme/zeta", "main", false), appRepo("acme/Alpha", "trunk", true),
		appRepo("acme/mid", "main", false), appRepo("acme/beta", "main", false), appRepo("acme/last", "main", false))
	f.install("bob", "all", appRepo("bob/x", "main", false))
	f.install("carl", "all", appRepo("carl/y", "main", false))
	log := &syncBuffer{}
	c := f.client(log)
	list, err := c.ReachableRepositories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := names(list), "acme/Alpha acme/beta acme/last acme/mid acme/zeta bob/x carl/y"; got != want {
		t.Errorf("repositories %q, want %q", got, want)
	}
	if a := list.Repositories[0]; a.DefaultBranch != "trunk" || !a.Archived || list.Repositories[1].Archived {
		t.Errorf("%+v", a)
	}
	if len(list.Unread) != 0 {
		t.Errorf("unread %+v", list.Unread)
	}
	missing := list.Missing
	if missing.Note == "" || missing.InstallURL != "https://github.example/apps/mine/installations/new" ||
		len(missing.Selected) != 1 || missing.Selected[0] != (protocol.SelectedInstallation{Account: "acme", URL: "https://github.example/installations/1"}) {
		t.Errorf("missing %+v", missing)
	}
	if len(f.bodies) != 3 {
		t.Fatalf("%d tokens", len(f.bodies))
	}
	for _, body := range f.bodies {
		if body != `{"permissions":{"metadata":"read"}}` {
			t.Errorf("the token asks for %s", body)
		}
	}
	// No token is held, by the client or in its cache, or logged.
	if len(c.tokens) != 0 || len(c.cache) != 0 {
		t.Errorf("held %d tokens, %d answers", len(c.tokens), len(c.cache))
	}
	if strings.Contains(log.String(), "ghs_") {
		t.Errorf("a token in the log:\n%s", log.String())
	}
}

func TestAnInstallationThatCannotBeReadIsNamed(t *testing.T) {
	for name, uri := range map[string]string{
		"token":      "/app/installations/2/access_tokens",
		"later page": "/installation/repositories?page=2",
	} {
		t.Run(name, func(t *testing.T) {
			f := newAppFake(t)
			f.install("acme", "all", appRepo("acme/a", "main", false))
			f.install("bob", "all", appRepo("bob/a", "main", false), appRepo("bob/b", "main", false), appRepo("bob/c", "main", false))
			f.install("carl", "all", appRepo("carl/a", "main", false))
			f.refuse[uri] = true
			log := &syncBuffer{}
			list, err := f.client(log).ReachableRepositories(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got := names(list); got != "acme/a carl/a" {
				t.Errorf("repositories %q", got)
			}
			if len(list.Unread) != 1 || list.Unread[0].Account != "bob" ||
				list.Unread[0].URL != "https://github.example/installations/2" || !strings.Contains(list.Unread[0].Error, "HTTP 500") {
				t.Errorf("unread %+v", list.Unread)
			}
			if strings.Contains(list.Unread[0].Error+log.String(), "ghs_") {
				t.Error("a token is told")
			}
		})
	}
}

func TestAFailedReadOfTheAppIsNoEmptyList(t *testing.T) {
	for _, uri := range []string{"/app", "/app/installations?per_page=100", "/app/installations?page=2"} {
		f := newAppFake(t)
		for _, account := range []string{"a", "b", "c"} {
			f.install(account, "all")
		}
		f.refuse[uri] = true
		if list, err := f.client(io.Discard).ReachableRepositories(context.Background()); err == nil {
			t.Errorf("%s refused: %+v", uri, list)
		}
	}
}

func TestAListThatTakesTooLongFails(t *testing.T) {
	f := newAppFake(t)
	f.install("acme", "all", appRepo("acme/a", "main", false))
	f.hang = "/installation/repositories"
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if list, err := f.client(io.Discard).ReachableRepositories(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%+v, %v", list, err)
	}
}

func TestAClientOfAPersonListsNoRepositoriesOfAnApp(t *testing.T) {
	c, err := NewPersonClient("t", ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReachableRepositories(context.Background()); err == nil {
		t.Error("a list without an app")
	}
}
