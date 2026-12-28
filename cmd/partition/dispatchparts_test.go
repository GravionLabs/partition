package main

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"
)

func TestParseDispatchFlags(t *testing.T) {
	t.Parallel()
	required := []string{"--listen", "192.168.1.10:8443", "--config", "p.yaml", "--cert", "c", "--key", "k"}
	var errOut bytes.Buffer
	f, ok := parseDispatchFlags(required, &errOut)
	if !ok {
		t.Fatalf("refused: %s", errOut.String())
	}
	if f.web() || f.reconcile != 0 || f.pidFile != "" {
		t.Errorf("without the optional flags: web %t, reconcile %s, pid file %q", f.web(), f.reconcile, f.pidFile)
	}
	f, ok = parseDispatchFlags(append(slices.Clone(required), "--reconcile", "2m", "--pid-file", "pid",
		"--web-listen", "192.168.1.10:8446", "--web-cert", "wc", "--web-key", "wk"), &errOut)
	if !ok {
		t.Fatalf("refused: %s", errOut.String())
	}
	if !f.web() || f.webCert != "wc" || f.webKey != "wk" || f.reconcile != 2*time.Minute || f.pidFile != "pid" {
		t.Errorf("flags = %+v", f)
	}
}

func TestTheSecretsOfTheDispatcherAreKeptOutOfTheLog(t *testing.T) {
	t.Parallel()
	const url = "postgres://partition:hunter2hunter2@server/partition"
	if got, want := (&dispatchFiles{}).secrets(url), []string{url, "hunter2hunter2"}; !slices.Equal(got, want) {
		t.Errorf("without GitHub and notify: %q, want %q", got, want)
	}
	files := dispatchFiles{github: &githubSettings{secret: []byte("webhook secret")}, address: "https://notify.example/topic"}
	if got, want := files.secrets(url), []string{url, "hunter2hunter2", "webhook secret", "https://notify.example/topic"}; !slices.Equal(got, want) {
		t.Errorf("secrets = %q, want %q", got, want)
	}
}

func TestWithoutAGitHubAppNothingReadsGitHub(t *testing.T) {
	t.Parallel()
	source, err := newSource(nil, nil, nil, nil)
	if err != nil || source != nil {
		t.Fatalf("newSource = %v, %v, want none", source, err)
	}
	r, err := newIntakeReaders(context.Background(), nil, source, &dispatchStore{})
	if err != nil {
		t.Fatal(err)
	}
	if r.blocked != nil || r.blockedOf != nil || r.held != nil || r.unreadableOf != nil || r.seenProposal != nil || r.openIssues != nil {
		t.Errorf("readers = %+v, want none", r)
	}
}

func TestStoppingABackgroundPartWaitsForItsEnd(t *testing.T) {
	t.Parallel()
	ended := false
	stop := background(context.Background(), func(ctx context.Context) {
		<-ctx.Done()
		time.Sleep(10 * time.Millisecond)
		ended = true
	})
	stop()
	if !ended {
		t.Error("stop returned before the part ended")
	}
}
