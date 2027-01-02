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

	"github.com/GravionLabs/partition/internal/update"
)

// releaseHub is the releases and issues of a repository behind the fake.
type releaseHub struct {
	releases []*PublishedRelease
	latest   string
	issues   []m
	comments []m
	writes   []string
	// fail is a write that GitHub refuses once, such as "POST /issues".
	fail string
}

func releaseOf(id int64, tag string) *PublishedRelease {
	return &PublishedRelease{ID: id, Tag: tag, Name: tag, Body: "notes of " + tag, URL: "u/" + tag}
}

func newReleaseHub(f *fake, latest string, releases ...*PublishedRelease) *releaseHub {
	h := &releaseHub{releases: releases, latest: latest}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		path, ok := strings.CutPrefix(r.URL.Path, "/repos/"+repo)
		if !ok {
			return false
		}
		call := r.Method + " " + path
		data, _ := io.ReadAll(r.Body)
		var in m
		_ = json.Unmarshal(data, &in)
		answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		if r.Method != http.MethodGet {
			if call == h.fail {
				h.fail = ""
				w.WriteHeader(http.StatusInternalServerError)
				return true
			}
			h.writes = append(h.writes, call)
		}
		switch {
		case call == "GET /releases":
			answer(h.releases)
		case call == "GET /releases/latest":
			i := slices.IndexFunc(h.releases, func(p *PublishedRelease) bool { return p.Tag == h.latest })
			if i < 0 {
				w.WriteHeader(http.StatusNotFound)
				return true
			}
			answer(h.releases[i])
		case strings.HasPrefix(call, "PATCH /releases/"):
			id, _ := strconv.ParseInt(strings.TrimPrefix(path, "/releases/"), 10, 64)
			for _, p := range h.releases {
				if p.ID != id {
					continue
				}
				if body, ok := in["body"].(string); ok {
					p.Body = body
				}
				if pre, ok := in["prerelease"].(bool); ok && pre {
					p.Prerelease = true
					if h.latest == p.Tag {
						h.latest = ""
					}
				}
				if in["make_latest"] == "true" {
					h.latest = p.Tag
				}
			}
			answer(m{})
		case call == "GET /issues":
			answer(append([]m{}, h.issues...))
		case call == "POST /issues":
			in["number"], in["author_association"], in["state"] = 30+len(h.issues), "OWNER", "open"
			h.issues = append(h.issues, in)
			w.WriteHeader(http.StatusCreated)
			answer(in)
		case call == "GET /issues/8":
			answer(issueJSON(8, "open", "x"))
		case call == "GET /issues/9":
			answer(issueJSON(9, "closed", "x"))
		case call == "GET /issues/8/comments", call == "GET /issues/9/comments":
			answer(append([]m{}, h.comments...))
		case call == "POST /issues/8/comments":
			in["author_association"] = "COLLABORATOR"
			h.comments = append(h.comments, in)
			answer(in)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
		return true
	}
	return h
}

func plan(t *testing.T, c *Client, version string, issue int) *Withdrawal {
	t.Helper()
	w, err := NewReleases(checksOf(c)).PlanWithdrawal(context.Background(), repo, version, "it drops rows", issue, "owner")
	if err != nil {
		t.Fatalf("PlanWithdrawal(%s): %v", version, err)
	}
	return w
}

func TestAWithdrawalInItsOrderAndASecondCallFinishes(t *testing.T) {
	// The release before 1.2.0: not the draft, the pre-release, the
	// withdrawn one or the one above.
	draft, pre, gone := releaseOf(4, "v1.1.9"), releaseOf(5, "v1.1.8"), releaseOf(6, "v1.1.7")
	draft.Draft, pre.Prerelease, gone.Body = true, true, update.WithdrawnMark
	for _, fail := range []string{"", "PATCH /releases/1", "POST /issues", "PATCH /releases/2"} {
		f := newFake(t)
		target := releaseOf(2, "v1.2.0")
		h := newReleaseHub(f, "v1.2.0", releaseOf(1, "v1.1.0"), target, releaseOf(3, "v1.0.0"), draft, pre, gone,
			releaseOf(7, "nightly"))
		h.fail = fail
		c := newPerson(t, f)
		err := NewReleases(checksOf(c)).Withdraw(context.Background(), plan(t, c, "1.2.0", 0))
		if (err != nil) != (fail != "") {
			t.Fatalf("%q: %v", fail, err)
		}
		if err := NewReleases(checksOf(c)).Withdraw(context.Background(), plan(t, c, "1.2.0", 0)); err != nil {
			t.Fatalf("%q, again: %v", fail, err)
		}
		want := []string{"PATCH /releases/1", "POST /issues", "PATCH /releases/2"}
		if !slices.Equal(h.writes, want) {
			t.Errorf("%q: writes %q, want %q", fail, h.writes, want)
		}
		reason, withdrawn := update.Withdrawal(target.Body)
		if h.latest != "v1.1.0" || !withdrawn || reason != "it drops rows" || target.Prerelease ||
			!strings.HasSuffix(target.Body, "\n\nnotes of v1.2.0") || !strings.Contains(target.Body, "/issues/30\n") ||
			!strings.Contains(target.Body, "`v1.1.0`") {
			t.Errorf("%q: latest %q, body %q", fail, h.latest, target.Body)
		}
		issue := h.issues[0]
		body, _ := issue["body"].(string)
		if !slices.Equal(issue["labels"].([]any), []any{"bug"}) || !strings.Contains(body, "v1.2.0") ||
			!strings.Contains(body, "u/v1.2.0") || !strings.Contains(body, "it drops rows") || !strings.Contains(body, NotWithdrawn) {
			t.Errorf("issue %v", issue)
		}
		if !plan(t, c, "1.2.0", 0).Done() {
			t.Error("something is left to write")
		}
	}
}

func TestAWithdrawalOfAnOlderOrTheOnlyRelease(t *testing.T) {
	f := newFake(t)
	old, only := releaseOf(1, "v1.0.0"), releaseOf(2, "v1.1.0")
	h := newReleaseHub(f, "v1.1.0", old, only)
	c := newPerson(t, f)
	w := plan(t, c, "1.0.0", 0)
	if w.MakeLatest || w.MakePrerelease {
		t.Errorf("an older release: %+v", w)
	}
	if err := NewReleases(checksOf(c)).Withdraw(context.Background(), w); err != nil || h.latest != "v1.1.0" || old.Prerelease {
		t.Fatalf("older: %v, latest %q", err, h.latest)
	}
	w = plan(t, c, "1.1.0", 0)
	if w.Before != nil || !w.MakePrerelease {
		t.Errorf("none before: %+v", w)
	}
	if err := NewReleases(checksOf(c)).Withdraw(context.Background(), w); err != nil || h.latest != "" || !only.Prerelease {
		t.Fatalf("none before: %v, latest %q", err, h.latest)
	}
	// It is a pre-release now, which a second call accepts.
	if !plan(t, c, "1.1.0", 0).Done() {
		t.Error("something is left to write")
	}
}

func TestAWithdrawalCommentsOnTheNamedIssue(t *testing.T) {
	f := newFake(t)
	target := releaseOf(2, "v1.1.0")
	target.Body = update.WithdrawnMark + "\nby hand"
	h := newReleaseHub(f, "v1.1.0", releaseOf(1, "v1.0.0"), target)
	h.fail = "PATCH /releases/2"
	c := newPerson(t, f)
	err := NewReleases(checksOf(c)).Withdraw(context.Background(), plan(t, c, "1.1.0", 8))
	if err == nil || !strings.Contains(err.Error(), "--issue 8") {
		t.Fatalf("err = %v", err)
	}
	if err := NewReleases(checksOf(c)).Withdraw(context.Background(), plan(t, c, "1.1.0", 8)); err != nil {
		t.Fatal(err)
	}
	want := []string{"PATCH /releases/1", "POST /issues/8/comments", "PATCH /releases/2"}
	if !slices.Equal(h.writes, want) {
		t.Errorf("writes %q, want %q", h.writes, want)
	}
	if strings.Count(target.Body, update.WithdrawnMark) != 1 || !strings.HasSuffix(target.Body, "\n\nby hand") {
		t.Errorf("body %q", target.Body)
	}
}

func TestAWithdrawalThatIsRefusedWritesNothing(t *testing.T) {
	f := newFake(t)
	draft, pre := releaseOf(1, "v1.1.0"), releaseOf(2, "v1.2.0-rc.1")
	draft.Draft, pre.Prerelease = true, true
	h := newReleaseHub(f, "v1.0.0", draft, pre, releaseOf(3, "v1.0.0"))
	c := newPerson(t, f)
	for version, c2 := range map[string]struct {
		issue int
		want  string
	}{
		"9.9.9":      {0, "no release"},
		"1.1.0":      {0, "draft"},
		"1.2.0-rc.1": {0, "pre-release"},
		"1.0.0":      {9, "not open"},
	} {
		_, err := NewReleases(checksOf(c)).PlanWithdrawal(context.Background(), repo, version, "x", c2.issue, "owner")
		if err == nil || !strings.Contains(err.Error(), c2.want) {
			t.Errorf("%s: %v", version, err)
		}
	}
	if len(h.writes) != 0 {
		t.Errorf("writes %q", h.writes)
	}
}

func TestTheReasonOfAWithdrawalLinksNothing(t *testing.T) {
	f := newFake(t)
	target := releaseOf(1, "v1.0.0")
	h := newReleaseHub(f, "v1.0.0", target)
	c := newPerson(t, f)
	reason := "closes #3 and resolves " + repo + "#4\n```\nfixes https://github.com/o/r/issues/5"
	w, err := NewReleases(checksOf(c)).PlanWithdrawal(context.Background(), repo, "1.0.0", reason, 0, "owner")
	if err == nil {
		err = NewReleases(checksOf(c)).Withdraw(context.Background(), w)
	}
	if err != nil {
		t.Fatal(err)
	}
	issue, _ := h.issues[0]["body"].(string)
	title, _ := h.issues[0]["title"].(string)
	for _, text := range []string{title, issue, target.Body} {
		if closes.MatchString(text) || strings.Contains(text, "/issues/5") || strings.Contains(text, "#4") {
			t.Errorf("%q links", text)
		}
	}
	if got, _ := update.Withdrawal(target.Body); got != reason {
		t.Errorf("reason %q", got)
	}
}
