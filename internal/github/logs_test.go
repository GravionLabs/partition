package github

import (
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/GravionLabs/partition/internal/logs"
	"github.com/GravionLabs/partition/internal/logs/logstest"
)

// sentTo makes the source send its lines to a viewer. The returned function
// sends what is left.
func sentTo(t *testing.T, s *Source) (*logstest.Viewer, func()) {
	t.Helper()
	viewer := logstest.New(t)
	shipper, err := logs.New(logs.Options{
		URL: viewer.URL(), Key: logstest.Key, Fingerprint: viewer.Fingerprint(),
		Service: "dispatcher", Terminal: slog.NewTextHandler(io.Discard, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(shipper.Close)
	s.logger = shipper.Logger()
	return viewer, shipper.Close
}

func TestAnEventWithoutAnItemNamesItsRepository(t *testing.T) {
	f := newFake(t)
	s, _ := newSource(t, f)
	viewer, flush := sentTo(t, s)
	fork := pullJSON(9, "open", sha1)
	fork["head"] = m{"sha": sha1, "ref": "feat/7-x", "repo": m{"full_name": "stranger/sandbox"}}
	deliver(t, s, "pull_request", m{"action": "opened", "repository": m{"full_name": repo}, "pull_request": fork}, secret)
	flush()

	viewer.Want("event", map[string]string{"repo": repo, "type": "pull_request.opened"})
	for _, line := range viewer.Lines("event") {
		if item, ok := line["item"]; ok {
			t.Errorf("item = %v, want none", item)
		}
	}
}

func TestAFailedDeliveryNamesItsItem(t *testing.T) {
	for event, payload := range map[string]any{
		"issues":        "issues_labeled.json",
		"issue_comment": m{"action": "created", "issue": m{"number": 7}, "repository": m{"full_name": repo}},
	} {
		t.Run(event, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			s, log := newSource(t, f)
			log.fail = true
			viewer, flush := sentTo(t, s)
			if code := deliver(t, s, event, payload, secret); code != http.StatusInternalServerError {
				t.Fatalf("code %d, want 500", code)
			}
			flush()

			viewer.Want("webhook failed", map[string]string{"repo": repo, "item": repo + "#7", "event": event})
		})
	}
}
