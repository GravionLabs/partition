package dispatcher

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/webauth"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
	"github.com/go-jose/go-jose/v4"
)

// webEnv is a server on the store with a web listener over HTTPS and an
// issuer of its own.
type webEnv struct {
	*env
	issuer *webauthtest.Issuer
	web    *httptest.Server
}

func newWebEnv(t *testing.T) *webEnv {
	t.Helper()
	return newWebEnvWith(t, Options{})
}

func newWebEnvWith(t *testing.T, opts Options) *webEnv {
	t.Helper()
	issuer := webauthtest.New(t)
	// The verifier goes by the clock of the server.
	var clock *fakeClock
	verifier, err := webauth.New(webauth.Options{
		Issuer: issuer.URL, Audience: webauthtest.Audience, KeysURL: issuer.KeysURL, Roots: issuer.Roots(),
		RolesClaim: "roles", AdminRole: "boss", OperatorRole: "hand", PromptEditorRole: "quill",
		Now: func() time.Time { return clock.Now() },
	})
	if err != nil {
		t.Fatal(err)
	}
	logViewer := ""
	if opts.Web != nil {
		logViewer = opts.Web.LogViewerURL
	}
	opts.Web = &WebOptions{
		LogViewerURL: logViewer,
		Verifier:     verifier, Issuer: issuer.URL, IssuerOrigin: "https://idp.test:8443", ClientID: "app", PromptEditorRole: "quill",
	}
	e := newEnv(t, opts)
	clock = e.clock
	ts := httptest.NewTLSServer(e.server.WebHandler())
	t.Cleanup(ts.Close)
	return &webEnv{env: e, issuer: issuer, web: ts}
}

// request sends a request to the web listener with an Authorization header
// ("" sends none).
func (e *webEnv) request(method, path, authorization string) (*http.Response, string) {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.ctx, method, e.web.URL+path, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp, err := e.web.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	// Every answer has the policy.
	csp := resp.Header.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'self';", "connect-src 'self' https://idp.test:8443;", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			e.t.Errorf("%s %s (%d): the policy %q lacks %q", method, path, resp.StatusCode, csp, want)
		}
	}
	return resp, strings.TrimSpace(string(body))
}

func (e *webEnv) me(token string) (int, string) {
	e.t.Helper()
	resp, body := e.request(http.MethodGet, pathMe, "Bearer "+token)
	return resp.StatusCode, body
}

func TestASignedInPersonIsRecognized(t *testing.T) {
	e := newWebEnv(t)
	if err := e.store.CreateUser(e.ctx, "alice", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	token := e.issuer.Token("account-1", e.clock.Now(), map[string]any{"roles": []string{"boss"}})

	status, body := e.me(token)
	if status != http.StatusForbidden || body != `{"error":"account_not_linked","sub":"account-1"}` {
		t.Errorf("without a link: %d %s", status, body)
	}
	if n := e.count(`SELECT count(*) FROM user_accounts`); n != 0 {
		t.Errorf("a sign-in made %d links", n)
	}
	if n := e.count(`SELECT count(*) FROM users`); n != 1 {
		t.Errorf("a sign-in made a user: %d users", n)
	}
	if err := e.store.LinkAccount(e.ctx, "alice", "account-1", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	status, body = e.me(token)
	if status != http.StatusOK || body != `{"user":"alice","roles":["admin"]}` {
		t.Errorf("linked: %d %s", status, body)
	}
	status, body = e.me(e.issuer.Token("account-1", e.clock.Now(), nil))
	if status != http.StatusOK || body != `{"user":"alice","roles":[]}` {
		t.Errorf("without roles: %d %s", status, body)
	}
	if len(e.log.lines("user=alice", "exchange=/v1/me", "status=200")) == 0 {
		t.Error("the sign-in is not logged with its user")
	}
}

func TestAWrongTokenIsRefused(t *testing.T) {
	e := newWebEnv(t)
	now := e.clock.Now()
	with := func(claims map[string]any) string { return e.issuer.Token("account-1", now, claims) }
	sign := func(alg jose.SignatureAlgorithm, key any) string {
		return e.issuer.Sign(alg, key, e.issuer.KeyID, e.issuer.Claims("account-1", now))
	}
	public, err := x509.MarshalPKIXPublicKey(&e.issuer.Key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	none := "eyJhbGciOiJub25lIiwia2lkIjoia2V5LTEifQ." + strings.Split(with(nil), ".")[1] + "."

	tokens := map[string]struct{ token, reason string }{
		"signature":  {sign(jose.RS256, webauthtest.NewKey(t)), webauth.ReasonInvalidSignature},
		"issuer":     {with(map[string]any{"iss": "https://other"}), webauth.ReasonWrongIssuer},
		"audience":   {with(map[string]any{"aud": "other"}), webauth.ReasonWrongAudience},
		"expired":    {with(map[string]any{"exp": now.Add(-time.Minute).Unix()}), webauth.ReasonExpired},
		"no expiry":  {with(map[string]any{"exp": nil}), webauth.ReasonMissingClaim},
		"no subject": {with(map[string]any{"sub": nil}), webauth.ReasonMissingClaim},
		"none":       {none, webauth.ReasonWrongAlgorithm},
		"HS256":      {sign(jose.HS256, public), webauth.ReasonWrongAlgorithm},
		"nonsense":   {"nonsense", webauth.ReasonMalformed},
	}
	for name, tc := range tokens {
		status, body := e.me(tc.token)
		if status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s, want 401", name, status, body)
		}
		if len(e.log.lines("outcome=refused:"+tc.reason)) == 0 {
			t.Errorf("%s: the reason %s is not logged", name, tc.reason)
		}
	}

	// The token is taken from the Authorization header only.
	good := with(nil)
	for _, path := range []string{pathMe, pathMe + "?access_token=" + good, pathMe + "?token=" + good} {
		if resp, body := e.request(http.MethodGet, path, ""); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("without the header: %d %s", resp.StatusCode, body)
		}
	}
	if resp, _ := e.request(http.MethodGet, pathMe, "Basic "+good); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("another scheme: %d", resp.StatusCode)
	}
	if status, _ := e.me(good); status != http.StatusForbidden {
		t.Errorf("the good token: %d", status)
	}

	// No token appears in a log line.
	logged := e.log.String()
	all := []string{good}
	for _, tc := range tokens {
		all = append(all, tc.token)
	}
	for _, token := range all {
		for _, part := range strings.Split(token, ".") {
			// The first part is the header, which is no secret and short.
			if len(part) > 60 && strings.Contains(logged, part) || token != "nonsense" && strings.Contains(logged, token) {
				t.Fatalf("the log holds a token:\n%s", logged)
			}
		}
	}
}

func TestKeysThatCannotBeReadAre503(t *testing.T) {
	e := newWebEnv(t)
	e.issuer.SetDown(true)
	token := e.issuer.Token("account-1", e.clock.Now(), nil)
	for range 2 {
		if status, body := e.me(token); status != http.StatusServiceUnavailable {
			t.Errorf("while the keys cannot be read: %d %s, want 503", status, body)
		}
	}
	if n := e.issuer.Reads(); n != 1 {
		t.Errorf("the keys were read %d times, want 1", n)
	}
	if strings.Contains(e.log.String(), token) {
		t.Error("the log holds the token")
	}
}

func TestTheConfigOfTheAppNeedsNoSignIn(t *testing.T) {
	e := newWebEnv(t)
	resp, body := e.request(http.MethodGet, pathWebConfig, "")
	want := `{"client_id":"app","issuer":"` + e.issuer.URL + `"}`
	if resp.StatusCode != http.StatusOK || body != want {
		t.Errorf("GET %s = %d %s, want %s", pathWebConfig, resp.StatusCode, body, want)
	}
	for _, path := range []string{"/", "/board", "/missing.js", "/api/x"} {
		e.request(http.MethodGet, path, "")
	}
	e.request(http.MethodPost, "/", "")
}

// Each listener has only its own: no exchange of workers on the web listener,
// whose read side refuses read and worker tokens, and nothing of the web app
// on the worker listener.
func TestTheListenersAreApart(t *testing.T) {
	e := newWebEnv(t)
	worker := e.worker("alice", "w", 1)
	read, err := e.store.CreateReadToken(e.ctx, "alice", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{protocol.PathRegister, protocol.PathPull, protocol.PathHeartbeat, protocol.PathEvents, protocol.PathResult} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			// GET /v1/events is the stream, which is checked below.
			if path == protocol.PathEvents && method == http.MethodGet {
				continue
			}
			for _, token := range []string{worker, read} {
				resp, body := e.request(method, path, "Bearer "+token)
				if resp.StatusCode != http.StatusNotFound {
					t.Errorf("%s %s on the web listener = %d %s, want 404", method, path, resp.StatusCode, body)
				}
			}
		}
	}
	for _, token := range []string{worker, read} {
		if status, _ := e.me(token); status != http.StatusUnauthorized {
			t.Errorf("a token of the worker listener signs in: %d", status)
		}
	}
	for _, path := range []string{protocol.PathState, protocol.PathStream + "?after=0", protocol.PathFindings + "?repo=a/b&number=1"} {
		for _, token := range []string{worker, read} {
			if resp, body := e.request(http.MethodGet, path, "Bearer "+token); resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("GET %s on the web listener = %d %s, want 401", path, resp.StatusCode, body)
			}
		}
	}

	// An access token is nothing on the worker listener, also of an admin.
	if err := e.store.LinkAccount(e.ctx, "alice", "account-1", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	token := e.issuer.Token("account-1", e.clock.Now(), map[string]any{"roles": []string{"boss"}})
	for _, path := range []string{protocol.PathState, protocol.PathStream + "?after=0", protocol.PathFindings + "?repo=a/b&number=1"} {
		resp := get(t, e.ctx, e.http.Client(), e.http.URL+path, token)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s with an access token = %d, want 401", path, resp.StatusCode)
		}
	}
	lease := protocol.Lease{LeaseID: "lease-1", FencingToken: 1}
	for path, body := range map[string]any{
		protocol.PathPull:      protocol.PullRequest{Header: header, Accounts: []protocol.Account{}},
		protocol.PathHeartbeat: protocol.HeartbeatRequest{Header: header, Lease: lease},
		protocol.PathEvents:    protocol.EventsRequest{Header: header, Lease: lease, Events: []protocol.EventEntry{}},
		protocol.PathResult:    protocol.ResultRequest{Header: header, Lease: lease, Outcome: protocol.OutcomeFailed},
	} {
		if status, out := e.post(path, token, body); status != http.StatusUnauthorized {
			t.Errorf("%s with an access token: %d %s", path, status, out)
		}
	}
	var registered protocol.RegisterResponse
	e.call(protocol.PathRegister, token, protocol.RegisterRequest{
		Header: header, Name: "w", Tags: []string{},
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: 1}, &registered)
	if registered.Accepted {
		t.Error("registered with an access token")
	}
	if strings.Contains(e.log.String(), token) {
		t.Error("the log holds the access token")
	}
	for _, path := range []string{"/", pathWebConfig, pathMe} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		e.server.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("GET %s on the worker listener = %d, want 404", path, w.Code)
		}
	}
}

func TestServeWebServesUntilItsContextEnds(t *testing.T) {
	e := newWebEnv(t)
	if err := e.server.ServeWeb(e.ctx, nil, nil); err == nil {
		t.Error("serving without a certificate")
	}
	certPEM, keyPEM, err := GenerateCert("127.0.0.1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan error, 1)
	go func() { done <- e.server.ServeWeb(ctx, ln, &tls.Config{Certificates: []tls.Certificate{pair}}) }()
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(certPEM)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	resp, err := client.Get("https://" + ln.Addr().String() + pathWebConfig)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d", resp.StatusCode)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("ServeWeb: %v", err)
	}
}

func TestTheConfigNamesTheClientOfTheCommandLineWhenThereIsOne(t *testing.T) {
	e := newEnv(t, Options{Web: &WebOptions{Issuer: "https://idp.test", ClientID: "app", CLIClientID: "cli"}})
	recorder := httptest.NewRecorder()
	e.server.WebHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, pathWebConfig, nil))
	want := `{"cli_client_id":"cli","client_id":"app","issuer":"https://idp.test"}`
	if got := strings.TrimSpace(recorder.Body.String()); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

func TestTheConfigNamesTheDocumentationUnlessTheLinksAreOff(t *testing.T) {
	for docs, want := range map[string]string{
		"https://docs.test/p": `{"client_id":"app","docs_url":"https://docs.test/p","issuer":"https://idp.test"}`,
		"":                    `{"client_id":"app","issuer":"https://idp.test"}`,
	} {
		e := newEnv(t, Options{Web: &WebOptions{Issuer: "https://idp.test", ClientID: "app", DocsURL: docs}})
		recorder := httptest.NewRecorder()
		e.server.WebHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, pathWebConfig, nil))
		if got := strings.TrimSpace(recorder.Body.String()); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

// The address of the log viewer is for a signed-in person only.
func TestOnlyASignedInPersonIsToldTheLogViewer(t *testing.T) {
	const address = "https://logs.example:8444"
	e := newWebEnvWith(t, Options{Web: &WebOptions{LogViewerURL: address}})
	if err := e.store.CreateUser(e.ctx, "alice", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.LinkAccount(e.ctx, "alice", "account-1", store.OnServer("")); err != nil {
		t.Fatal(err)
	}
	status, body := e.me(e.issuer.Token("account-1", e.clock.Now(), nil))
	if status != http.StatusOK || body != `{"user":"alice","roles":[],"log_viewer_url":"`+address+`"}` {
		t.Errorf("me: %d %s", status, body)
	}
	resp, body := e.request(http.MethodGet, pathWebConfig, "")
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "logs.example") {
		t.Errorf("config.json: %d %s", resp.StatusCode, body)
	}
}
