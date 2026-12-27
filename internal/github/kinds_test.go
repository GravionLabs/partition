package github

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

func TestParseCostLimit(t *testing.T) {
	for body, want := range map[string]float64{
		"Cost limit: 5 USD": 5, "- Cost limit: 2.50 USD\r\n": 2.5, "Cost limit: `3 USD`": 3,
		"Cost limit: 5 USD\nCost limit: 5 USD": 5,
		"":                                     0, "Cost limit: 5": 0, "Cost limit: 5 EUR": 0, "Cost limit: $5": 0, "Cost limit: -1 USD": 0,
		"Cost limit: 0 USD": 0, "Cost limit: 5 USD or so": 0, "Cost limit: 5 USD\nCost limit: 6 USD": 0,
		"<!-- Cost limit: 5 USD -->": 0, "```\nCost limit: 5 USD\n```": 0, "The Cost limit: 5 USD": 0,
	} {
		if got := parseCostLimit(body); got != want {
			t.Errorf("%q: %v, want %v", body, got, want)
		}
	}
}

type repoSet = Repositories

// kindSet are repositories that refuse by the rules of a configuration.
type kindSet struct {
	repoSet
	file *config.File
}

func (k kindSet) KindRefusal(repo string, labels []string, costLimit bool) string {
	return k.file.KindRefusal(repo, labels, costLimit)
}

// keptItems is a store with one item, or none.
type keptItems struct {
	item *store.Item
}

func (k keptItems) WatchedItems(context.Context, string) ([]int, error) { return nil, nil }

func (k keptItems) HandoverPulls(context.Context) ([]store.ItemPull, error) { return nil, nil }

func (k keptItems) ItemBase(context.Context, store.ItemRef) (string, error) { return "", nil }

func (k keptItems) GetItem(context.Context, store.ItemRef) (store.Item, error) {
	if k.item == nil {
		return store.Item{}, store.ErrNotFound
	}
	return *k.item, nil
}

// refused reads issue 7 with these labels and this text, marked ready, and
// returns the source, its log and the comments it posted.
func refused(t *testing.T, items *store.Item, text string, labels ...string) (*Source, *memory, *[]string) {
	t.Helper()
	f := newFake(t)
	i := issueJSON(7, "open", text, append([]string{"ready"}, labels...)...)
	f.set("/issues/7", i)
	f.set("/issues/7/comments?per_page=100", []m{markJSON(text, "OWNER", "owner")})
	f.set("/issues/7/dependencies/blocked_by?per_page=100", []m{})
	f.set("/issues?state=open&labels=ready&per_page=100", []m{i})
	f.set("/collaborators/owner/permission", m{"permission": "admin"})
	f.pulls()
	posted := &[]string{}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/issues/7/comments") {
			return false
		}
		var body struct {
			Body string `json:"body"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		*posted = append(*posted, body.Body)
		comments := []m{markJSON(text, "OWNER", "owner")}
		for _, p := range *posted {
			comments = append(comments, m{"body": p, "user": m{"login": "partition[bot]", "type": "Bot"}})
		}
		data, _ := json.Marshal(comments)
		f.bodies["/repos/"+repo+"/issues/7/comments?per_page=100"] = string(data)
		w.WriteHeader(http.StatusCreated)
		return true
	}
	s, log := newSource(t, f)
	// No route of the file gives a kind its flow.
	s.UseRepositories(func() Repositories { return kindSet{repoSet: fixed{s}, file: &config.File{}} })
	s.UseItems(keptItems{item: items})
	return s, log, posted
}

func TestAnIssueItsKindRefusesIsNotAcceptedAndGetsOneComment(t *testing.T) {
	for name, c := range map[string]struct {
		labels []string
		says   []string
	}{
		"two kinds":            {[]string{"flow:research", "flow:bug"}, []string{"flow:research", "flow:bug"}},
		"risky without route":  {[]string{"flow:risky"}, []string{"flow:risky", "no route"}},
		"review without route": {[]string{flow.LabelReview}, []string{flow.LabelReview, "no route"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, log, posted := refused(t, nil, body7, c.labels...)
			reconcile(t, s)
			if err := s.ObserveItem(context.Background(), ViaReader, repo, 7); err != nil {
				t.Fatal(err)
			}
			equal(t, log.keys())
			if len(*posted) != 1 {
				t.Fatalf("comments %q", *posted)
			}
			for _, part := range c.says {
				if !strings.Contains((*posted)[0], part) {
					t.Errorf("no %q in %q", part, (*posted)[0])
				}
			}
			held, _ := s.HeldOf([]string{repo})
			if len(held) != 1 || held[0].Code != store.IntakeKind {
				t.Errorf("held %+v", held)
			}
		})
	}
}

// An item with a stored policy keeps its kind: a label set later does not
// refuse it, also not after its text changed.
func TestAnItemWithAPolicyIsNotRefusedForALabel(t *testing.T) {
	item := &store.Item{FlowName: "default", Policy: json.RawMessage(`{}`)}
	s, log, posted := refused(t, item, body7, "flow:risky")
	reconcile(t, s)
	if got := log.keys(); len(got) != 1 || !strings.HasPrefix(got[0], events.ItemAccepted) {
		t.Errorf("events %q", got)
	}
	if len(*posted) != 0 {
		t.Errorf("comments %q", *posted)
	}
}

func TestAReportNeedsItsCostLimitInTheText(t *testing.T) {
	report := &store.Item{FlowName: flow.NameReport, Policy: json.RawMessage(`{}`)}
	s, log, posted := refused(t, report, body7, "flow:research")
	reconcile(t, s)
	equal(t, log.keys())
	if len(*posted) != 1 || !strings.Contains((*posted)[0], "Cost limit: <amount> USD") {
		t.Fatalf("comments %q", *posted)
	}

	s, log, posted = refused(t, report, body7+"Cost limit: 4 USD\r\n", "flow:research")
	reconcile(t, s)
	i := slices.IndexFunc(log.events, func(e store.NewEvent) bool { return e.Type == events.ItemAccepted })
	if i < 0 || len(*posted) != 0 {
		t.Fatalf("events %q, comments %q", log.keys(), *posted)
	}
	var accepted events.Item
	if err := json.Unmarshal(log.events[i].Payload, &accepted); err != nil || accepted.CostLimitUSD != 4 {
		t.Errorf("accepted %+v, %v", accepted, err)
	}
}

func TestAKindLabelSetAfterTheAcceptanceChangesNothing(t *testing.T) {
	f := newFake(t)
	f.ready(body7)
	f.pulls()
	s, log := newSource(t, f)
	s.UseRepositories(func() Repositories { return kindSet{repoSet: fixed{s}, file: &config.File{}} })
	reconcile(t, s)
	f.ready(body7, "flow:risky")
	if err := s.ObserveItem(context.Background(), ViaWebhook, repo, 7); err != nil {
		t.Fatal(err)
	}
	equal(t, log.keys(), accepted(hash7))
	if n := f.count("POST /repos/" + repo + "/issues/7/comments"); n != 0 {
		t.Errorf("%d comments", n)
	}
}
