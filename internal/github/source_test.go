package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/store"
)

// The hash of body7 with LF line endings, computed with sha256sum.
const hash7 = "c057872824f13e8c9cda4c70b51448080130e36fd18e3a971b858391594edc63"

func accepted(hash string) string {
	return "item.accepted " + repo + "#7/ready/" + hash
}

func withdrawn(hash string) string {
	return "item.withdrawn " + repo + "#7/withdrawn/" + hash
}

func TestTheAuthorOfAPullRequestIsInItsEvent(t *testing.T) {
	f := newFake(t)
	s, log := newSource(t, f)
	var delivery m
	if err := json.Unmarshal([]byte(`{"action":"opened","repository":{"full_name":"`+repo+`"},"pull_request":{"number":9,`+
		`"state":"open","user":{"login":"renovate[bot]","type":"Bot"},"head":{"sha":"`+sha1+`","ref":"renovate/a",`+
		`"repo":{"full_name":"`+repo+`"}},"base":{"ref":"main"}}}`), &delivery); err != nil {
		t.Fatal(err)
	}
	if code := deliver(t, s, "pull_request", delivery, secret); code != http.StatusOK {
		t.Fatalf("code %d", code)
	}
	got := payload[events.Pull](t, log, events.PullOpened)
	if len(got) != 1 || got[0].Author != "renovate[bot]" || got[0].AuthorType != events.AuthorBot {
		t.Errorf("%+v", got)
	}
}

func TestWebhookAndReaderGiveOneEvent(t *testing.T) {
	f := newFake(t)
	f.ready(body7, "needs:macos", "needs:docker")
	f.pulls(pullJSON(9, "open", sha1))
	f.set("/commits/"+sha1+"/check-suites?per_page=100", m{"check_suites": []m{
		{"status": "completed", "conclusion": "success", "latest_check_runs_count": 2},
		{"status": "queued", "conclusion": nil, "latest_check_runs_count": 0},
	}})
	s, log := newSource(t, f)

	for event, payload := range map[string]string{"issues": "issues_labeled.json"} {
		if code := deliver(t, s, event, payload, secret); code != http.StatusOK {
			t.Fatalf("%s: %d", event, code)
		}
	}
	for _, d := range [][2]string{{"pull_request", "pull_request_opened.json"}, {"check_suite", "check_suite_completed.json"}} {
		if code := deliver(t, s, d[0], d[1], secret); code != http.StatusOK {
			t.Fatalf("%s: %d", d[0], code)
		}
	}
	want := []string{
		accepted(hash7),
		"pull_request.opened " + repo + "#9/head/" + sha1,
		"checks.completed " + repo + "#9/checks/" + sha1 + "/success",
	}
	equal(t, log.keys(), want...)
	reconcile(t, s)
	equal(t, log.keys(), want...)

	var item events.Item
	if err := json.Unmarshal(log.events[0].Payload, &item); err != nil || !slices.Equal(item.RequiredTags, []string{"docker", "macos"}) {
		t.Errorf("item = %+v, %v", item, err)
	}
	if want := []string{"ready", "needs:macos", "needs:docker"}; !slices.Equal(item.Labels, want) {
		t.Errorf("labels = %v, want all labels of the issue %v", item.Labels, want)
	}
	for _, ev := range log.events {
		if ev.Item == nil || ev.Item.Number != 7 || ev.Item.Repo != repo {
			t.Errorf("%s belongs to %v", ev.Key, ev.Item)
		}
	}
	counts := s.TakeCounts()
	if counts[ViaWebhook] != (SourceCount{New: 3}) || counts[ViaReader] != (SourceCount{Duplicate: 2}) {
		t.Errorf("counts = %+v", counts)
	}
}

func TestReaderAloneThenWebhookIsADuplicate(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	s, log := newSource(t, f)
	reconcile(t, s)
	equal(t, log.keys(), accepted(hash7))
	deliver(t, s, "issues", "issues_labeled.json", secret)
	equal(t, log.keys(), accepted(hash7))
}

func TestOnlyAValidMarkAccepts(t *testing.T) {
	tests := map[string]func(f *fake){
		"no label": func(f *fake) { f.set("/issues/7", issueJSON(7, "open", body7)) },
		"closed":   func(f *fake) { f.set("/issues/7", issueJSON(7, "closed", body7, "ready")) },
		"collecting issue of a refine run": func(f *fake) {
			f.set("/issues/7", issueJSON(7, "open", body7, "ready", "Partition:Refinement"))
		},
		"no mark": func(f *fake) { f.set("/issues/7/comments?per_page=100", []m{}) },
		"edited body": func(f *fake) {
			f.set("/issues/7", issueJSON(7, "open", body7+"more", "ready"))
		},
		"mark of a stranger": func(f *fake) {
			f.set("/issues/7/comments?per_page=100", []m{markJSON(body7, "NONE", "owner")})
		},
		"mark of a reader": func(f *fake) { f.set("/collaborators/owner/permission", m{"permission": "read"}) },
		"a later mark for another text": func(f *fake) {
			f.set("/issues/7/comments?per_page=100", []m{markJSON(body7, "OWNER", "owner"), markJSON("other", "OWNER", "owner")})
		},
		"marker not at the start": func(f *fake) {
			c := markJSON(body7, "OWNER", "owner")
			c["body"] = "> " + c["body"].(string)
			f.set("/issues/7/comments?per_page=100", []m{c})
		},
		"open blocker": func(f *fake) {
			f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{{"number": 3, "state": "open"}})
		},
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			change(f)
			s, log := newSource(t, f)
			if code := deliver(t, s, "issues", "issues_labeled.json", secret); code != http.StatusOK {
				t.Fatalf("code %d", code)
			}
			equal(t, log.keys())
		})
	}
}

func TestClosedBlockersDoNotHoldBack(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{{"number": 3, "state": "closed"}})
	s, log := newSource(t, f)
	deliver(t, s, "issues", "issues_labeled.json", secret)
	equal(t, log.keys(), accepted(hash7))
}

func TestAFailedPermissionReadNeitherAcceptsNorWithdraws(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	s, log := newSource(t, f)
	deliver(t, s, "issues", "issues_labeled.json", secret)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/repos/"+repo+"/collaborators/owner/permission" {
			w.WriteHeader(http.StatusBadGateway)
			return true
		}
		return false
	}
	if code := deliver(t, s, "issues", "issues_labeled.json", secret); code != http.StatusInternalServerError {
		t.Errorf("code %d, want 500", code)
	}
	equal(t, log.keys(), accepted(hash7))
}

func TestAnAcceptanceIsWithdrawn(t *testing.T) {
	tests := map[string]func(f *fake){
		"label removed": func(f *fake) { f.set("/issues/7", issueJSON(7, "open", body7)) },
		"closed":        func(f *fake) { f.set("/issues/7", issueJSON(7, "closed", body7, "ready")) },
		"edited":        func(f *fake) { f.set("/issues/7", issueJSON(7, "open", "new text", "ready")) },
		"labeled as a collecting issue": func(f *fake) {
			f.set("/issues/7", issueJSON(7, "open", body7, "ready", "partition:refinement"))
		},
		"deleted": func(f *fake) { delete(f.bodies, "/repos/"+repo+"/issues/7") },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.ready(body7)
			f.pulls()
			s, log := newSource(t, f)
			reconcile(t, s)
			change(f)
			// The list no longer holds it: the reader still looks.
			f.set("/issues?state=open&labels=ready&per_page=100", []m{})
			reconcile(t, s)
			reconcile(t, s)
			equal(t, log.keys(), accepted(hash7), withdrawn(hash7))
		})
	}
}

func TestANewAcceptanceAfterAnEdit(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	s, log := newSource(t, f)
	reconcile(t, s)
	f.ready("second text")
	reconcile(t, s)
	equal(t, log.keys(), accepted(hash7), withdrawn(hash7), accepted(bodyHash("second text"))+"/2")
}

// The same text is accepted again when the accept label comes back, once per
// withdrawal and whichever path sees it.
func TestTheSameTextIsAcceptedAgainAfterAWithdrawal(t *testing.T) {
	f := newFake(t)
	f.pulls()
	s, log := newSource(t, f)
	want := []string{}
	for _, suffix := range []string{"", "/2", "/4"} {
		f.ready(body7)
		reconcile(t, s)
		deliver(t, s, "issues", "issues_labeled.json", secret)
		reconcile(t, s)
		want = append(want, accepted(hash7)+suffix)
		equal(t, log.keys(), want...)
		f.set("/issues/7", issueJSON(7, "open", body7))
		f.set("/issues?state=open&labels=ready&per_page=100", []m{})
		reconcile(t, s)
		reconcile(t, s)
		want = append(want, withdrawn(hash7)+suffix)
		equal(t, log.keys(), want...)
	}
}

func TestABlockerAfterTheAcceptanceDoesNotWithdraw(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	s, log := newSource(t, f)
	reconcile(t, s)
	f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{{"number": 3, "state": "open"}})
	reconcile(t, s)
	equal(t, log.keys(), accepted(hash7))
}

func TestPullRequestLifecycle(t *testing.T) {
	f := newFake(t)
	f.set("/issues?state=open&labels=ready&per_page=100", []m{})
	f.pulls(pullJSON(9, "open", sha1), pullJSON(10, "open", sha1))
	for _, head := range []string{sha1, sha2} {
		f.set("/commits/"+head+"/check-suites?per_page=100", m{"check_suites": []m{}})
	}
	s, log := newSource(t, f)
	reconcile(t, s)
	f.pulls(pullJSON(9, "open", sha2), pullJSON(10, "open", sha1))
	reconcile(t, s)
	merged := pullJSON(9, "closed", sha2)
	merged["merged"] = true
	f.set("/pulls/9", merged)
	f.set("/pulls/10", pullJSON(10, "closed", sha1))
	f.pulls()
	reconcile(t, s)
	reconcile(t, s)
	equal(t, log.keys(),
		"pull_request.opened "+repo+"#9/head/"+sha1,
		"pull_request.opened "+repo+"#10/head/"+sha1,
		"pull_request.head_changed "+repo+"#9/head/"+sha2,
		"pull_request.merged "+repo+"#9/merged",
		"pull_request.closed "+repo+"#10/closed/"+sha1,
	)
	if n := f.count("GET /repos/" + repo + "/pulls/"); n != 2 {
		t.Errorf("closed pull requests were read %d times, want 2", n)
	}
	// The webhook of the merge is the same event.
	deliver(t, s, "pull_request", m{"action": "closed", "repository": m{"full_name": repo}, "pull_request": merged}, secret)
	if len(log.keys()) != 5 {
		t.Errorf("events = %q", log.keys())
	}
}

func TestAForkPullRequestBelongsToNoItem(t *testing.T) {
	f := newFake(t)
	s, log := newSource(t, f)
	fork := pullJSON(9, "open", sha1)
	fork["head"] = m{"sha": sha1, "ref": "feat/7-x", "repo": m{"full_name": "stranger/sandbox"}}
	deliver(t, s, "pull_request", m{"action": "opened", "repository": m{"full_name": repo}, "pull_request": fork}, secret)
	if len(log.events) != 1 || log.events[0].Item != nil {
		t.Errorf("events = %+v", log.events)
	}
}

// The pull request of a task, such as that of onboard, delivers no item,
// though its body closes an issue, as one filled from a template does.
func TestAPullRequestOfATaskBelongsToNoItem(t *testing.T) {
	f := newFake(t)
	s, log := newSource(t, f)
	pr := pullJSON(9, "open", sha1)
	pr["head"] = m{"sha": sha1, "ref": "agent/task-16", "repo": m{"full_name": repo}}
	pr["body"] = "Closes #4"
	deliver(t, s, "pull_request", m{"action": "opened", "repository": m{"full_name": repo}, "pull_request": pr}, secret)
	pr["head"] = m{"sha": sha2, "ref": "agent/task-16", "repo": m{"full_name": repo}}
	deliver(t, s, "pull_request", m{"action": "synchronize", "repository": m{"full_name": repo}, "pull_request": pr}, secret)
	pr["merged"] = true
	deliver(t, s, "pull_request", m{"action": "closed", "repository": m{"full_name": repo}, "pull_request": pr}, secret)

	equal(t, log.keys(),
		"pull_request.opened "+repo+"#9/head/"+sha1,
		"pull_request.head_changed "+repo+"#9/head/"+sha2,
		"pull_request.merged "+repo+"#9/merged",
	)
	for _, ev := range log.events {
		if ev.Item != nil {
			t.Errorf("%s touches the item %s", ev.Type, ev.Item)
		}
	}
}

// A pull request into another branch than the base of its repository, such as
// a release pull request, delivers no item, whatever its body and branch say.
func TestAPullRequestIntoAnotherBranchBelongsToNoItem(t *testing.T) {
	for base, delivers := range map[string]bool{"release/next": true, "main": false} {
		t.Run(base, func(t *testing.T) {
			f := newFake(t)
			f.set("/commits/"+sha1+"/check-suites?per_page=100", m{"check_suites": []m{
				{"status": "completed", "conclusion": "success", "latest_check_runs_count": 1},
			}})
			s, log := newSource(t, f)
			s.UseBases(func(string) string { return "release/next" })
			pr := pullJSON(9, "open", sha1)
			pr["base"] = m{"ref": base}
			deliver(t, s, "pull_request", m{"action": "opened", "repository": m{"full_name": repo}, "pull_request": pr}, secret)
			deliver(t, s, "check_suite", "check_suite_completed.json", secret)
			deliver(t, s, "pull_request", m{"action": "closed", "repository": m{"full_name": repo}, "pull_request": pr}, secret)
			pr["merged"] = true
			deliver(t, s, "pull_request", m{"action": "closed", "repository": m{"full_name": repo}, "pull_request": pr}, secret)

			equal(t, log.keys(),
				"pull_request.opened "+repo+"#9/head/"+sha1,
				"checks.completed "+repo+"#9/checks/"+sha1+"/success",
				"pull_request.closed "+repo+"#9/closed/"+sha1,
				"pull_request.merged "+repo+"#9/merged",
			)
			for _, ev := range log.events {
				if (ev.Item != nil) != delivers {
					t.Errorf("%s belongs to %v", ev.Key, ev.Item)
				}
			}
		})
	}
}

// knownItems are the items a store knows: those watched, and the base each
// item was accepted with.
type knownItems struct {
	watched []int
	bases   map[int]string
	err     error
}

func (k *knownItems) WatchedItems(context.Context, string) ([]int, error) {
	return slices.Clone(k.watched), nil
}

func (k *knownItems) HandoverPulls(context.Context) ([]store.ItemPull, error) { return nil, nil }

func (k *knownItems) ItemBase(_ context.Context, item store.ItemRef) (string, error) {
	return k.bases[item.Number], k.err
}

// An item keeps the base of its acceptance: after the base of its repository
// changed, its pull request goes into the old one.
func TestAPullRequestGoesByTheBaseOfItsItem(t *testing.T) {
	for name, c := range map[string]struct {
		accepted, into string
		delivers       bool
	}{
		"into the accepted base": {accepted: "release/next", into: "release/next", delivers: true},
		"into the new base":      {accepted: "release/next", into: "main"},
		"without a stored base":  {into: "main", delivers: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			s, log := newSource(t, f)
			s.UseBases(func(string) string { return "main" })
			s.UseItems(&knownItems{bases: map[int]string{7: c.accepted}})
			pr := pullJSON(9, "open", sha1)
			pr["base"] = m{"ref": c.into}
			deliver(t, s, "pull_request", m{"action": "opened", "repository": m{"full_name": repo}, "pull_request": pr}, secret)
			if len(log.events) != 1 || (log.events[0].Item != nil) != c.delivers {
				t.Errorf("events = %+v", log.events)
			}
		})
	}
}

// An event without its item would stay so, as its key is written once.
func TestAFailedReadOfTheBaseWritesNoPullRequestEvent(t *testing.T) {
	f := newFake(t)
	s, log := newSource(t, f)
	failure := errors.New("no database")
	s.UseItems(&knownItems{err: failure})
	for _, p := range []pull{{Number: 9, Body: "Closes #7"}, {Number: 10, Body: "Closes #7", Merged: true}} {
		p.Head.SHA = sha1
		p.Head.Repo = &struct {
			FullName string `json:"full_name"`
		}{FullName: repo}
		observe := s.observeHead
		if p.Merged {
			observe = s.observeClosed
		}
		if err := observe(context.Background(), ViaReader, repo, p); !errors.Is(err, failure) {
			t.Errorf("#%d: %v", p.Number, err)
		}
	}
	if len(log.events) != 0 {
		t.Errorf("events = %q", log.keys())
	}
}

func TestChecksCompleted(t *testing.T) {
	suite := func(status, conclusion string, runs int) m {
		return m{"status": status, "conclusion": conclusion, "latest_check_runs_count": runs}
	}
	tests := map[string]struct {
		suites []m
		want   string
	}{
		"none":              {nil, ""},
		"only empty suites": {[]m{suite("queued", "", 0)}, ""},
		"one still runs":    {[]m{suite("completed", "failure", 1), suite("in_progress", "", 1)}, ""},
		"skipped":           {[]m{suite("completed", "skipped", 1), suite("completed", "neutral", 1)}, "success"},
		"one fails":         {[]m{suite("completed", "success", 1), suite("completed", "timed_out", 1)}, "failure"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.set("/commits/"+sha1+"/check-suites?per_page=100", m{"check_suites": tt.suites})
			s, log := newSource(t, f)
			if code := deliver(t, s, "check_suite", "check_suite_completed.json", secret); code != http.StatusOK {
				t.Fatalf("code %d", code)
			}
			if tt.want == "" {
				equal(t, log.keys())
			} else {
				equal(t, log.keys(), "checks.completed "+repo+"#9/checks/"+sha1+"/"+tt.want)
			}
		})
	}
}

func TestWebhookRefusesAWrongSignature(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	s, log := newSource(t, f)
	for name, key := range map[string]string{"missing": "", "forged": "another-secret"} {
		if code := deliver(t, s, "pull_request", "pull_request_opened.json", key); code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, code)
		}
		if code := deliver(t, s, "issues", "issues_labeled.json", key); code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", name, code)
		}
	}
	equal(t, log.keys())
	if len(f.calls) != 0 {
		t.Errorf("GitHub was read: %q", f.calls)
	}
}

func TestWebhookAcknowledgesAndIgnores(t *testing.T) {
	f := newFake(t)
	s, log := newSource(t, f)
	other := m{"action": "labeled", "issue": m{"number": 7}, "repository": m{"full_name": "stranger/repo"}}
	onPull := m{"action": "created", "issue": m{"number": 7, "pull_request": m{}}, "repository": m{"full_name": repo}}
	for event, payload := range map[string]any{
		"issues":        other,
		"issue_comment": onPull,
		"ping":          m{"zen": "x"},
		"pull_request":  m{"action": "labeled", "repository": m{"full_name": repo}, "pull_request": pullJSON(9, "open", sha1)},
	} {
		if code := deliver(t, s, event, payload, secret); code != http.StatusAccepted {
			t.Errorf("%s: %d, want 202", event, code)
		}
	}
	equal(t, log.keys())
	if len(f.calls) != 0 {
		t.Errorf("GitHub was read: %q", f.calls)
	}
}

func TestWebhookAnswers500WhenTheAppendFails(t *testing.T) {
	f := newFake(t)
	s, log := newSource(t, f)
	log.fail = true
	if code := deliver(t, s, "pull_request", "pull_request_opened.json", secret); code != http.StatusInternalServerError {
		t.Errorf("code %d, want 500", code)
	}
}

// An edited title accepts nothing again; the next acceptance has it.
func TestAnEditedTitleShowsAtTheNextAcceptance(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	s, log := newSource(t, f)
	reconcile(t, s)

	edit := func(body string) {
		f.ready(body)
		issue := issueJSON(7, "open", body, "ready")
		issue["title"] = "edited"
		f.set("/issues?state=open&labels=ready&per_page=100", []m{issue})
		f.set("/issues/7", issue)
		reconcile(t, s)
		deliver(t, s, "issues", "issues_labeled.json", secret)
	}
	titleOf := func(i int) string {
		var item events.Item
		if err := json.Unmarshal(log.events[i].Payload, &item); err != nil {
			t.Fatal(err)
		}
		return item.Title
	}
	edit(body7)
	equal(t, log.keys(), accepted(hash7))
	if got := titleOf(0); got != "[PBI] feat: x" {
		t.Errorf("title %q", got)
	}
	edit("second text")
	equal(t, log.keys(), accepted(hash7), withdrawn(hash7), accepted(bodyHash("second text"))+"/2")
	if got := titleOf(2); got != "edited" {
		t.Errorf("title %q", got)
	}
}
