package signin_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/signin"
	"github.com/GravionLabs/partition/internal/signin/signintest"
)

// login signs in at the stand-in without waiting and returns the file, what the
// person read, the waits and the error.
func login(t *testing.T, p *signintest.Provider) (string, string, []time.Duration, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "partition", "login.json")
	var out bytes.Buffer
	var waits []time.Duration
	err := signin.Login(t.Context(), signin.LoginOptions{Web: p.URL, CAFile: p.Keys.CAFile(), File: file, Out: &out,
		Wait: func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }})
	if strings.Contains(out.String(), "SECRET") || err != nil && strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("a secret is told: %q %v", out.String(), err)
	}
	return file, out.String(), waits, err
}

func signedIn(t *testing.T) (*signintest.Provider, string) {
	t.Helper()
	p := signintest.New(t)
	file, _, _, err := login(t, p)
	if err != nil {
		t.Fatal(err)
	}
	return p, file
}

func TestLoginKeepsTheRefreshTokenAndSlowsDownWhenAsked(t *testing.T) {
	p := signintest.New(t)
	p.Set(func(s *signintest.State) { s.Answers = []string{"authorization_pending", "slow_down"} })
	file, out, waits, err := login(t, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{p.URL + "/verify", "ABCD-EFGH", "Signed in as alice, roles: admin."} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing in %q", want, out)
		}
	}
	if want := []time.Duration{time.Second, time.Second, 6 * time.Second}; !slices.Equal(waits, want) {
		t.Errorf("waits %v, want %v", waits, want)
	}
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), "refresh-SECRET-1") || strings.Contains(string(data), "eyJ") {
		t.Errorf("the file keeps the refresh token and no access token: %s", data)
	}
}

func TestARefusedSignInSaysWhatToDo(t *testing.T) {
	for name, tt := range map[string]struct {
		set  func(*signintest.State)
		want []string
	}{
		"refused": {func(s *signintest.State) { s.Answers = []string{"access_denied"} }, []string{"refused", "partition login again"}},
		"expired": {func(s *signintest.State) { s.Answers = []string{"expired_token"} }, []string{"expired", "partition login again"}},
		"too late": {func(s *signintest.State) {
			s.ExpiresIn, s.Answers = 1, []string{"authorization_pending"}
		}, []string{"expired", "partition login again"}},
		"no client at the provider": {func(s *signintest.State) { s.NoClient = true },
			[]string{signintest.ClientID, "docs/watching.md", "web app is not affected"}},
		"no client named": {func(s *signintest.State) { s.NoCLIClient = true }, []string{"web.cli_client_id"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := signintest.New(t)
			p.Set(tt.set)
			file, _, _, err := login(t, p)
			if err == nil {
				t.Fatal("signed in")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("%q is missing in %q", want, err)
				}
			}
			if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a file is there: %v", err)
			}
		})
	}
}

func TestAReplacedRefreshTokenIsStoredAndTwoProcessesShareIt(t *testing.T) {
	_, file := signedIn(t)
	var sessions []*signin.Session
	for range 2 {
		s, err := signin.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, s)
	}
	// Each token is good once, so the second needs what the first stored.
	var group sync.WaitGroup
	for _, s := range sessions {
		group.Go(func() {
			if _, err := s.AccessToken(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	data, _ := os.ReadFile(file)
	if !strings.Contains(string(data), "refresh-SECRET-3") {
		t.Errorf("the newest refresh token is not stored: %s", data)
	}
	if got := sessions[0].Redact("a refresh-SECRET-1 b"); strings.Contains(got, "SECRET") {
		t.Errorf("not redacted: %q", got)
	}
}

func TestAnEndedSignInSaysToSignInAgain(t *testing.T) {
	p, file := signedIn(t)
	p.EndSessions()
	s, err := signin.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.AccessToken(t.Context())
	if !errors.Is(err, signin.ErrEnded) || !strings.Contains(err.Error(), "partition login") {
		t.Errorf("%v", err)
	}
	if err := signin.Logout(t.Context(), file); err != nil {
		t.Error(err)
	}
}

func TestAFileWithAnotherModeIsRefused(t *testing.T) {
	p, file := signedIn(t)
	if err := os.Chmod(file, 0o640); err != nil {
		t.Fatal(err)
	}
	_, open := signin.Open(file)
	again := signin.Login(t.Context(), signin.LoginOptions{Web: p.URL, CAFile: p.Keys.CAFile(), File: file, Out: &bytes.Buffer{}})
	for _, err := range []error{open, again, signin.Logout(t.Context(), file)} {
		if err == nil || !strings.Contains(err.Error(), "0600") {
			t.Errorf("%v", err)
		}
	}
}

func TestLogoutEndsTheSessionAndRemovesTheFile(t *testing.T) {
	p, file := signedIn(t)
	p.Set(func(s *signintest.State) { s.Down = true })
	if err := signin.Logout(t.Context(), file); err == nil || !strings.Contains(err.Error(), "partition logout again") {
		t.Errorf("provider down: %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the file is gone though the session is not ended: %v", err)
	}
	p.Set(func(s *signintest.State) { s.Down = false })
	if err := signin.Logout(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) || p.Sessions() != 0 {
		t.Errorf("file %v, sessions %d", err, p.Sessions())
	}
	if err := signin.Logout(t.Context(), file); !errors.Is(err, signin.ErrNotSignedIn) {
		t.Errorf("twice: %v", err)
	}
}
