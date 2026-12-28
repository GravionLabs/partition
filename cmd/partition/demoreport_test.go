package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/protocol"
)

var writeDemoReport = flag.Bool("write-demo-report", false, "write the report of the demo the web app is tested with")

// demoReport is the report of the demo that web/src/app/items/period.spec.ts
// holds the list of items to.
const demoReport = "../../web/src/testing/demo-report.json"

// Not parallel: it sets environment variables.
func TestTheWebAppIsTestedWithTheReportOfTheDemo(t *testing.T) {
	config := demoConfig(t)
	pool, s := demoStore(t)
	ctx := context.Background()
	settings, _, err := loadSettings(config, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	// A fixed start, so that every load gives the same times.
	now := time.Date(2026, 12, 22, 18, 0, 0, 0, time.UTC)
	if err := demo.Load(ctx, pool, settings, demo.Options{Now: now, SinceMidnight: 12 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	repos, err := dispatcher.NewStoredRepositories(ctx, s, settings, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	server, err := dispatcher.New(dispatcher.Options{
		Store: s, Now: func() time.Time { return now },
		Repositories: func() dispatcher.ReadRepositories { return repos.Current() },
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.CreateReadToken(ctx, demo.User, true)
	if err != nil {
		t.Fatal(err)
	}
	query := url.Values{
		"since": {now.Add(-24 * time.Hour).Format(time.RFC3339)}, "until": {now.Add(time.Hour).Format(time.RFC3339)},
	}
	request := httptest.NewRequest(http.MethodGet, protocol.PathReport+"?"+query.Encode(), nil)
	request.Header.Set("Authorization", "Bearer "+token)
	answer := httptest.NewRecorder()
	server.Handler().ServeHTTP(answer, request)
	if answer.Code != http.StatusOK {
		t.Fatalf("report: %d %s", answer.Code, answer.Body)
	}
	var got bytes.Buffer
	if err := json.Indent(&got, answer.Body.Bytes(), "", "  "); err != nil {
		t.Fatal(err)
	}
	got.WriteByte('\n')
	if *writeDemoReport {
		if err := os.WriteFile(demoReport, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(demoReport)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Errorf("the report of the demo changed; write it with go test ./cmd/partition -run %s -write-demo-report\n%s",
			t.Name(), got.String())
	}
}
