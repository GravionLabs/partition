package logs

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs/logstest"
)

func TestDeliverCutsLongLinesAndRemovesSecrets(t *testing.T) {
	viewer := logstest.New(t)
	s, err := New(Options{
		URL: viewer.URL(), Key: logstest.Key, Fingerprint: viewer.Fingerprint(),
		Service: "dispatcher", Terminal: slog.DiscardHandler,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	findings := make([]any, 500)
	for i := range findings {
		findings[i] = map[string]any{"text": strings.Repeat("ä", 20000)}
	}
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	err = s.Deliver(context.Background(), []Line{
		{Time: now, Message: "long", Fields: map[string]any{"item": "a/b#1", "data": map[string]any{"findings": findings}}},
		{Time: now, Message: "secret", Fields: map[string]any{"data": map[string]any{"list": []any{"key " + logstest.Key}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	long := viewer.Lines("long")
	if len(long) != 1 || long[0]["item"] != "a/b#1" {
		t.Fatalf("lines %v", long)
	}
	if data, _ := json.Marshal(long[0]); len(data) > maxLineBytes {
		t.Errorf("a line of %d bytes", len(data))
	}
	if strings.Contains(viewer.Raw(), logstest.Key) || len(viewer.Lines("secret")) != 1 {
		t.Errorf("the secret was sent: %v", viewer.Lines("secret"))
	}
}

func TestDeliverSaysWhenTheViewerTakesNothing(t *testing.T) {
	viewer := logstest.New(t)
	s, err := New(Options{
		URL: viewer.URL(), Key: "another-key-of-the-test", Fingerprint: viewer.Fingerprint(),
		Service: "dispatcher", Terminal: slog.DiscardHandler,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.Deliver(context.Background(), []Line{{Message: "a"}}); err == nil {
		t.Error("no error")
	}
}
