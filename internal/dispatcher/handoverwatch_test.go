package dispatcher

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/report"
)

// A person merges the pull request of a handed-over item. The read of the
// handovers, the reader and a webhook see it: the item ends as merged, with one
// event, and is counted once as merged by hand.
func TestAMergeByAPersonOfAHandoverIsCountedOnce(t *testing.T) {
	t.Parallel()
	e := handedOver(t, 0)
	pr := object{"number": 12, "state": "open", "body": "Closes #7",
		"head": object{"sha": headA, "ref": "agent/7-delivery", "repo": object{"full_name": repo}},
		"base": object{"ref": "main"}}
	gh := &hub{bodies: map[string]any{}}
	gh.set("/repos/"+repo+"/pulls/12", pr)
	gh.set("/repos/"+repo+"/pulls?state=open&per_page=100", []object{pr})
	api := httptest.NewServer(gh)
	t.Cleanup(api.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	client, err := github.NewClient(github.ClientOptions{AppID: "1", APIURL: api.URL,
		Key: pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})})
	if err != nil {
		t.Fatal(err)
	}
	source, err := github.NewSource(github.NewChecks(client, nil), github.NewIssues(github.NewRequirements(client)), e.store, []string{repo}, nil)
	if err != nil {
		t.Fatal(err)
	}
	source.UseItems(e.store)
	// The hub has not all a read takes; what it has is read.
	_ = source.Reconcile(e.ctx)

	pr["state"], pr["merged"] = "closed", true
	gh.set("/repos/"+repo+"/pulls/12", pr)
	gh.set("/repos/"+repo+"/pulls?state=open&per_page=100", []object{})
	merges := func() int {
		return e.count(`SELECT count(*) FROM events WHERE type = $1`, events.PullMerged)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		source.Run(ctx, time.Hour)
	}()
	for deadline := time.Now().Add(10 * time.Second); merges() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the merge was not recorded")
		}
	}
	cancel()
	<-done
	_ = source.Reconcile(e.ctx)

	body, err := json.Marshal(object{"action": "closed", "repository": object{"full_name": repo}, "pull_request": pr})
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write(body)
	req := httptest.NewRequest(http.MethodPost, github.WebhookPath, strings.NewReader(string(body)))
	req.Header.Set("X-GitHub-Event", "pull_request")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()
	source.Webhook([]byte("secret")).ServeHTTP(rec, req)
	if rec.Code >= http.StatusBadRequest {
		t.Fatalf("webhook: %d %s", rec.Code, rec.Body)
	}
	e.react()

	if n := merges(); n != 1 {
		t.Errorf("%d events of the merge, want 1", n)
	}
	if e.step() != flow.StepMerged {
		t.Errorf("step %s, want merged", e.step())
	}
	got, err := report.Read(e.ctx, e.store, start, start.Add(24*time.Hour), repo)
	if err != nil {
		t.Fatal(err)
	}
	if got.Totals.MergedByHand != 1 || got.Totals.Merged != 0 {
		t.Errorf("merged by hand %d, by partition %d; want 1 and 0", got.Totals.MergedByHand, got.Totals.Merged)
	}
}
