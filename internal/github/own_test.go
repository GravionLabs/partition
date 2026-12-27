package github

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// stamp puts an author on a text, or on what an issue event did.
type stamp func(key string, v m) m

func stampOf(login, kind string, app int) stamp {
	return func(key string, v m) m {
		v[key] = m{"login": login, "type": kind}
		if app != 0 {
			v["performed_via_github_app"] = m{"id": app}
		}
		return v
	}
}

// ownPlaces are the places that look for a text of partition. Each sets up
// GitHub with the text of the author and says whether it was taken for one of
// partition.
var ownPlaces = map[string]func(t *testing.T, f *fake, c *Client, by stamp) bool{
	"a proposal": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		mark := events.ProposalMark{Entry: "task-1/5/1", Fingerprints: []string{strings.Repeat("a", 64)}}
		f.set(strings.TrimPrefix(proposalList, "/repos/"+repo), []m{by("user", issueJSON(1, "open", mark.String()))})
		got, err := c.Proposals(context.Background(), repo, []string{config.ProposalLabel}, nil)
		ok(t, err)
		return len(got) == 1
	},
	"the issue of a fault": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		mark := events.FaultMark{Release: 4, Candidate: 1, Fault: 2}
		f.set("/issues?state=all&since=2026-12-19T00%3A00%3A00Z&per_page=100", []m{by("user", issueJSON(1, "open", mark.String()))})
		got, err := c.FaultIssues(context.Background(), repo, events.FaultMark{Release: 4}, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), nil)
		ok(t, err)
		return len(got) == 1 && got[0].Mark == mark
	},
	"the comment of a fault": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		mark := events.FaultMark{Release: 4, Candidate: 1, Fault: 2}
		f.set("/issues/7/comments?per_page=100", []m{by("user", m{"body": mark.String() + "\nseen"})})
		written := f.writes(t, nil, nil)
		ok(t, c.CommentFault(context.Background(), repo, 7, mark, mark.String()+"\nseen"))
		return len(*written) == 0
	},
	"the issue of a flaky check": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues?state=open&sort=created&direction=asc&per_page=100", []m{by("user", issueJSON(5, "open", flakyMark("test")))})
		f.set("/issues/5/comments?per_page=100", []m{})
		got, err := c.ReportFlaky(context.Background(), repo, "test", nil, false)
		ok(t, err)
		return got.Number == 5
	},
	"the comment of a flaky check": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		mine := stampOf("partition[bot]", "Bot", 1)
		f.set("/issues?state=open&sort=created&direction=asc&per_page=100", []m{mine("user", issueJSON(5, "open", flakyMark("test")))})
		f.set("/issues/5/comments?per_page=100", []m{by("user", m{"body": flakyMark("test") + "\n" + sha1,
			"created_at": "2026-12-01T00:00:00Z"})})
		written := f.writes(t, nil, nil)
		_, err := c.ReportFlaky(context.Background(), repo, "test", []events.FlakyCheck{{Commit: sha1, Pull: 3}}, false)
		ok(t, err)
		return len(*written) == 0
	},
	"the comment of a refusal": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues/7/comments?per_page=100", []m{by("user", m{"body": refusedMark("hash", "why") + "\nno"})})
		written := f.writes(t, nil, nil)
		ok(t, c.sayRefused(context.Background(), repo, 7, "hash", "why"))
		return len(*written) == 0
	},
	"who took the plan label off": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		event := func(id int, kind, name string, minute int) m {
			return m{"id": id, "event": kind, "label": m{"name": name},
				"created_at": time.Date(2026, 12, 1, 0, minute, 0, 0, time.UTC)}
		}
		person := stampOf("owner", "User", 0)
		f.set("/issues/12/events?per_page=100", []m{
			person("actor", event(1, "labeled", "agent:plan", 0)),
			by("actor", event(2, "unlabeled", "agent:plan", 10)),
			person("actor", event(3, "labeled", "partition:plan", 11)),
		})
		set, _, err := c.labelEvent(context.Background(), repo, 12, []string{"partition:plan", "agent:plan"})
		ok(t, err)
		// After partition took it off, the new name asks anew; else it is an
		// exchange of the names.
		return set == 3
	},
	"the collecting issue": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		mark := events.RefinementMark(2, "abc")
		f.set("/issues?state=all&since=2026-12-19T00%3A00%3A00Z&per_page=100", []m{by("user", issueJSON(1, "open", mark))})
		got, err := c.FindRefinement(context.Background(), repo, mark, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC))
		ok(t, err)
		return got == 1
	},
	"the comment on the collecting issue": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		body := events.RefinementCommentMark(1, "issue=3 version=1", 1, 1) + "\nx"
		f.set("/issues/30/comments?per_page=100", []m{by("user", m{"body": body})})
		written := f.writes(t, nil, nil)
		ok(t, c.CommentRefinement(context.Background(), repo, 30, body))
		return len(*written) == 0
	},
	"a part of a split": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues/12/dependencies/blocked_by?per_page=100", []m{})
		f.set("/issues/12/dependencies/blocking?per_page=100",
			[]m{by("user", issueJSON(50, "open", events.SplitPartMark(repo, 12, 2, "0123456789abcdef")))})
		got, err := c.SplitContext(context.Background(), repo, 12)
		ok(t, err)
		return len(got.Blocking) == 0
	},
	"why a release pull request was closed": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/pulls?state=open&head=GravionLabs%3Apartition%2Frelease-1-1&per_page=100", []m{{"number": 12, "state": "open"}})
		f.set("/issues/12/comments?per_page=100", []m{by("user", m{"body": releaseMark + "\nclosed"})})
		written := f.writes(t, nil, nil)
		ok(t, c.CloseRelease(context.Background(), repo, "partition/release-1-1", "why"))
		return !slices.ContainsFunc(*written, func(w string) bool { return strings.HasPrefix(w, "POST ") })
	},
	"the comment of a report": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues/7", issueJSON(7, "closed", body7))
		f.set("", m{"private": true})
		f.set("/issues/7/comments?per_page=100", []m{by("user", m{"id": 9, "body": protocol.ReportMark + "\nold"})})
		written := f.writes(t, nil, nil)
		_, err := c.PublishReport(context.Background(), store.ItemRef{Repo: repo, Number: 7}, protocol.Report{})
		ok(t, err)
		return len(*written) == 1 && strings.HasPrefix((*written)[0], "PATCH /issues/comments/9 ")
	},
	"a release mark that is there": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues/7", issueJSON(7, "open", body7, "ready"))
		f.set("/issues/7/comments?per_page=100", []m{by("user",
			m{"body": "<!-- ready: sha256=" + bodyHash(body7) + " -->\nReady " + releaseLine(4)})})
		written := f.writes(t, nil, nil)
		ok(t, c.WriteReleaseMark(context.Background(), store.ItemRef{Repo: repo, Number: 7}, bodyHash(body7), []string{"ready"}, 4))
		return len(*written) == 0
	},
	"a ready mark with a record": func(t *testing.T, _ *fake, c *Client, by stamp) bool {
		var co comment
		roundTrip(t, by("user", m{"body": "<!-- ready: sha256=" + bodyHash(body7) + " -->", "author_association": "NONE"}), &co)
		at, err := c.countingMark(context.Background(), repo, []comment{co},
			func(string) (bool, error) { return true, nil })
		ok(t, err)
		return at == 0
	},
	"the comment of a dependency update": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues/31", issueJSON(31, "open", "text"))
		f.set("/issues/31/comments?per_page=100", []m{by("user", m{"body": dependencyEndMark(9, events.DependencyGreen),
			"created_at": "2026-12-01T00:00:00Z"})})
		written := f.writes(t, nil, nil)
		_, err := c.ReportDependency(context.Background(), repo,
			events.DependencyReport{Pull: 9, Head: sha1, News: events.DependencyGreen, Issue: 31})
		ok(t, err)
		return len(*written) == 0
	},
	"the issue of a dependency update": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues?state=all&sort=created&direction=asc&per_page=100&since=2026-12-19T00%3A00%3A00Z",
			[]m{by("user", issueJSON(31, "open", dependencyMark(9)))})
		got, err := c.dependencyIssue(context.Background(), repo, 9, time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC))
		ok(t, err)
		return got != nil
	},
	"the issue of dependency alerts": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues?state=open&sort=created&direction=asc&per_page=100",
			[]m{by("user", issueJSON(5, "open", alertsMarkStart+"1"+alertsMarkEnd))})
		f.set("/issues?state=all&sort=created&direction=asc&per_page=100&since=2026-12-01T00%3A00%3A00Z", []m{})
		f.writes(t, map[string]string{"POST /issues": `{"number":40}`}, nil)
		got, err := c.ReportAlerts(context.Background(), repo, events.AlertReport{Base: "main",
			Alerts: []events.DependencyAlert{{Number: 1, CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}}})
		ok(t, err)
		return len(got) == 1 && got[0].Issue == 5
	},
	"the issue of code scanning alerts": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues?state=open&sort=created&direction=asc&per_page=100",
			[]m{by("user", issueJSON(5, "open", scanningMarkStart+"b1"+scanningMarkEnd))})
		got, err := c.CodeScanningIssues(context.Background(), repo, time.Time{})
		ok(t, err)
		return len(got) == 1
	},
	"a comment on a pull request": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues/3/comments?per_page=100", []m{by("user", m{"body": "<!-- partition: k -->\ntext"})})
		written := f.writes(t, nil, nil)
		ok(t, c.CommentRelease(context.Background(), repo, 3, "<!-- partition: k -->", "text"))
		return len(*written) == 0
	},
	"the comment of a close": func(t *testing.T, f *fake, c *Client, by stamp) bool {
		f.set("/issues/7", issueJSON(7, "open", body7))
		f.set("/issues/7/comments?per_page=100", []m{by("user", m{"body": closeMark(12)})})
		written := f.writes(t, nil, nil)
		ok(t, c.Close(context.Background(), store.ItemRef{Repo: repo, Number: 7}, 12))
		return !slices.ContainsFunc(*written, func(w string) bool { return strings.HasPrefix(w, "POST ") })
	},
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func roundTrip(t *testing.T, in, out any) {
	t.Helper()
	data, err := json.Marshal(in)
	ok(t, err)
	ok(t, json.Unmarshal(data, out))
}

func TestOnlyATextOfTheAppOfPartitionCounts(t *testing.T) {
	authors := map[string]struct {
		by   stamp
		want bool
	}{
		"the app":                       {stampOf("partition[bot]", "Bot", 1), true},
		"its bot, with no app named":    {stampOf("Partition[bot]", "Bot", 0), true},
		"another app":                   {stampOf("other[bot]", "Bot", 2), false},
		"another bot, with no app":      {stampOf("other[bot]", "Bot", 0), false},
		"a person without rights":       {stampOf("stranger", "User", 0), false},
		"a person through partition":    {stampOf("stranger", "User", 1), false},
		"another app with the bot name": {stampOf("partition[bot]", "Bot", 2), false},
	}
	for place, run := range ownPlaces {
		for name, a := range authors {
			t.Run(place+"/"+name, func(t *testing.T) {
				f := newFake(t)
				if got := run(t, f, newAppClient(t, f), a.by); got != a.want {
					t.Errorf("taken for partition's = %v, want %v", got, a.want)
				}
			})
		}
	}
}

func TestTheLoginOfTheBotIsReadOnceAndOnlyWhenNoAppIsNamed(t *testing.T) {
	f := newFake(t)
	c := newAppClient(t, f)
	bot := &author{Login: "partition[bot]", Type: "Bot"}
	mine, err := c.own(context.Background(), bot, &viaApp{ID: 1})
	if ok(t, err); !mine || f.count("GET /app") != 0 {
		t.Fatalf("own = %v after %d reads of the app", mine, f.count("GET /app"))
	}
	for range 2 {
		mine, err = c.own(context.Background(), bot, nil)
		ok(t, err)
	}
	if !mine || f.count("GET /app") != 1 {
		t.Errorf("own = %v after %d reads of the app, want one", mine, f.count("GET /app"))
	}
}

// Taking a failed read for "not its own" would write the text a second time.
func TestAFailedReadOfTheBotLoginWritesNothing(t *testing.T) {
	f := newFake(t)
	f.set("/issues/7/comments?per_page=100", []m{{"body": releaseMark, "user": m{"login": "partition[bot]", "type": "Bot"}}})
	var writes int
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/app" {
			w.WriteHeader(http.StatusBadGateway)
			return true
		}
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/repos/") {
			writes++
		}
		return false
	}
	err := newAppClient(t, f).CommentRelease(context.Background(), repo, 7, releaseMark, "text")
	if err == nil || writes != 0 {
		t.Errorf("error %v, %d writes", err, writes)
	}
}
