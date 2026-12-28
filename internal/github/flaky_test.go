package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
)

const (
	suitesPath = "/commits/" + sha1 + "/check-suites?per_page=100"
	runsPath   = "/commits/" + sha1 + "/check-runs?filter=latest&per_page=100"
)

// suites ends the checks of pull request 9.
func suites(f *fake, conclusion string) {
	f.set("/pulls/9", pullJSON(9, "open", sha1))
	f.set(suitesPath, m{"check_suites": []m{{"status": "completed", "conclusion": conclusion, "latest_check_runs_count": 1}}})
}

func payload[T any](t *testing.T, log *memory, typ string) []T {
	t.Helper()
	var out []T
	for _, ev := range log.events {
		if ev.Type != typ {
			continue
		}
		var p T
		if err := json.Unmarshal(ev.Payload, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func checksDone(t *testing.T, s *Source) {
	t.Helper()
	if code := deliver(t, s, "check_suite", "check_suite_completed.json", secret); code != http.StatusOK {
		t.Fatalf("code %d", code)
	}
}

func TestChecksCompletedNamesTheChecksThatFailed(t *testing.T) {
	f := newFake(t)
	suites(f, "failure")
	runs := []m{checkRun("lint", "success"), checkRun("slow", "cancelled"), checkRun("test", "failure"),
		checkRun("test", "failure"), checkRun("e2e", "timed_out")}
	for i := range 25 {
		runs = append(runs, checkRun("shard "+strconv.Itoa(i), "failure"))
	}
	f.set(runsPath, m{"check_runs": runs})
	s, log := newSource(t, f)
	checksDone(t, s)
	got := payload[events.Checks](t, log, events.ChecksCompleted)
	if len(got) != 1 || len(got[0].Failed) != events.MaxFailedChecks {
		t.Fatalf("%+v", got)
	}
	want := events.FailedCheck{Name: "test", URL: "https://github.com/run/test"}
	if got[0].Failed[0] != want || got[0].Failed[1].Name != "e2e" {
		t.Errorf("failed %+v", got[0].Failed[:2])
	}
	equal(t, log.keys(), opened9, "checks.completed "+repo+"#9/checks/"+sha1+"/failure")
}

func TestAFailedReadOfTheNamesDoesNotHoldBackTheEvent(t *testing.T) {
	f := newFake(t)
	suites(f, "failure")
	s, log := newSource(t, f)
	checksDone(t, s)
	equal(t, log.keys(), opened9, "checks.completed "+repo+"#9/checks/"+sha1+"/failure")
	if raw := string(log.events[1].Payload); strings.Contains(raw, "failed_checks") {
		t.Errorf("payload %s", raw)
	}
}

// An event of before the field is still read.
func TestChecksWithoutFailedChecksStayValid(t *testing.T) {
	var p events.Checks
	err := json.Unmarshal([]byte(`{"pull":9,"head":"`+sha1+`","conclusion":"failure"}`), &p)
	if err != nil || p.Failed != nil || p.Conclusion != events.ConclusionFailure {
		t.Errorf("%+v, %v", p, err)
	}
}

func TestACheckThatFailedAndPassedOnOneCommitIsFlakyOnce(t *testing.T) {
	f := newFake(t)
	suites(f, "failure")
	f.set(runsPath, m{"check_runs": []m{checkRun("test", "failure"), checkRun("slow", "cancelled")}})
	s, log := newSource(t, f)
	checksDone(t, s)
	suites(f, "success")
	checksDone(t, s)
	checksDone(t, s)
	failure := "checks.completed " + repo + "#9/checks/" + sha1 + "/failure"
	success := "checks.completed " + repo + "#9/checks/" + sha1 + "/success"
	equal(t, log.keys(), opened9, failure, success, "check.flaky "+repo+"#0/check.flaky/"+sha1+"/test")
	got := payload[events.FlakyCheck](t, log, events.CheckFlaky)
	want := events.FlakyCheck{Repo: repo, Check: "test", URL: "https://github.com/run/test", Commit: sha1, Pull: 9, Item: 7}
	if len(got) != 1 || got[0] != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	for _, ev := range log.events {
		if ev.Type == events.CheckFlaky && ev.Item != nil {
			t.Error("check.flaky belongs to an item, so it would wake a flow")
		}
	}
}

func TestPassingOnAnotherCommitOrACancelledCheckIsNotFlaky(t *testing.T) {
	t.Run("another commit", func(t *testing.T) {
		f := newFake(t)
		suites(f, "failure")
		f.set(runsPath, m{"check_runs": []m{checkRun("test", "failure")}})
		s, log := newSource(t, f)
		checksDone(t, s)
		f.set("/commits/"+sha2+"/check-suites?per_page=100", m{"check_suites": []m{
			{"status": "completed", "conclusion": "success", "latest_check_runs_count": 1},
		}})
		if err := s.observeChecks(context.Background(), ViaReader, repo, 9, sha2); err != nil {
			t.Fatal(err)
		}
		if got := payload[events.FlakyCheck](t, log, events.CheckFlaky); len(got) != 0 {
			t.Errorf("%+v", got)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		f := newFake(t)
		suites(f, "cancelled")
		f.set(runsPath, m{"check_runs": []m{checkRun("test", "cancelled")}})
		s, log := newSource(t, f)
		checksDone(t, s)
		suites(f, "success")
		checksDone(t, s)
		if got := payload[events.FlakyCheck](t, log, events.CheckFlaky); len(got) != 0 {
			t.Errorf("%+v", got)
		}
	})
}

// issues makes the fake hold the issues and comments that are written.
type issues struct {
	f        *fake
	issues   []m
	comments []m
	writes   []string
}

func newIssues(t *testing.T) (*issues, *Client) {
	t.Helper()
	f := newFake(t)
	i := &issues{f: f}
	const list = "/issues?state=open&sort=created&direction=asc&per_page=100"
	const comments = "/issues/31/comments?per_page=100"
	f.set(list, []m{})
	f.set(comments, []m{})
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/repos/") {
			return false
		}
		data, _ := io.ReadAll(r.Body)
		var body m
		if err := json.Unmarshal(data, &body); err != nil {
			t.Error(err)
		}
		i.writes = append(i.writes, r.URL.Path[len("/repos/"+repo):]+" "+string(data))
		body["user"] = m{"type": "Bot", "login": "partition[bot]"}
		body["created_at"] = f.now.Format(time.RFC3339)
		var key string
		var all []m
		if strings.HasSuffix(r.URL.Path, "/comments") {
			i.comments = append(i.comments, body)
			key, all = comments, i.comments
		} else {
			body["number"] = 31
			i.issues = append(i.issues, body)
			key, all = list, i.issues
		}
		// set takes the lock the handler holds.
		data, _ = json.Marshal(all)
		f.bodies["/repos/"+repo+key] = string(data)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"number":31}`))
		return true
	}
	return i, newAppClient(t, f)
}

func flakyCase(commit string) events.FlakyCheck {
	return events.FlakyCheck{Repo: repo, Check: "test `#1` @octocat", URL: "https://github.com/run/1", Commit: commit, Pull: 9}
}

func TestOneIssuePerFlakyCheckWithACommentADay(t *testing.T) {
	i, client := newIssues(t)
	ctx := context.Background()
	check := flakyCase(sha1).Check
	report := func(create bool, commits ...string) events.FlakyIssue {
		t.Helper()
		var cases []events.FlakyCheck
		for _, c := range commits {
			cases = append(cases, flakyCase(c))
		}
		got, err := client.ReportFlaky(ctx, repo, check, cases, create)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := report(false, sha1); got.Number != 0 || len(i.writes) != 0 {
		t.Fatalf("%+v, %q", got, i.writes)
	}
	if got := report(true, sha1, sha2); got.Number != 31 || len(i.writes) != 1 {
		t.Fatalf("%+v, %q", got, i.writes)
	}
	body := i.issues[0]["body"].(string)
	code := "``test `#1` @octocat``"
	for _, want := range []string{flakyMark(check), code, sha1, sha2, "<https://github.com/run/1>"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q:\n%s", want, body)
		}
	}
	if title := i.issues[0]["title"]; title != "Flaky check "+code {
		t.Errorf("title %q", title)
	}
	if labels := i.issues[0]["labels"].([]any); !slices.Equal(labels, []any{"bug"}) {
		t.Errorf("labels %v", labels)
	}
	// The same cases again, as after a stop between the write and its record.
	if got := report(true, sha1, sha2); got.Number != 31 || !got.Wait.IsZero() || len(i.writes) != 1 {
		t.Fatalf("%+v, %q", got, i.writes)
	}
	if got := report(true, sha1, sha2, sha3); !got.Wait.IsZero() || len(i.writes) != 2 {
		t.Fatalf("%+v, %q", got, i.writes)
	}
	if c := i.comments[0]["body"].(string); !strings.Contains(c, sha3) || strings.Contains(c, sha2) {
		t.Errorf("comment %s", c)
	}
	first := i.f.Now()
	i.f.advance(time.Hour)
	if got := report(true, sha3, sha4); !got.Wait.Equal(first.Add(24*time.Hour)) || len(i.writes) != 2 {
		t.Fatalf("%+v, %q", got, i.writes)
	}
	i.f.advance(23 * time.Hour)
	if got := report(true, sha3, sha4); !got.Wait.IsZero() || len(i.writes) != 3 {
		t.Fatalf("%+v, %q", got, i.writes)
	}
}

// The mark of another author is not the issue of the check.
func TestAMarkOfAPersonIsNotTheIssue(t *testing.T) {
	i, client := newIssues(t)
	i.f.set("/issues?state=open&sort=created&direction=asc&per_page=100", []m{
		{"number": 5, "body": flakyMark("test"), "user": m{"type": "User"}},
	})
	got, err := client.ReportFlaky(context.Background(), repo, "test", []events.FlakyCheck{flakyCase(sha1)}, false)
	if err != nil || got.Number != 0 || len(i.writes) != 0 {
		t.Errorf("%+v, %v, %q", got, err, i.writes)
	}
}
