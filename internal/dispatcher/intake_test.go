package dispatcher

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// intakeOf reads the intake of a token from the listener of the workers.
func (e *env) intakeOf(token string) protocol.ReadIntake {
	e.t.Helper()
	status, body := e.get(protocol.PathIntake, token)
	return decodeIntake(e.t, status, body)
}

func decodeIntake(t *testing.T, status int, body string) protocol.ReadIntake {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("intake: %d %s", status, body)
	}
	if err := protocol.ValidateReadIntake([]byte(body)); err != nil {
		t.Fatalf("%v\n%s", err, body)
	}
	var out protocol.ReadIntake
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func intakeRefs(in protocol.ReadIntake) []string {
	out := []string{}
	for _, i := range in.Issues {
		out = append(out, i.Repo+"#"+strconv.Itoa(i.Number)+" "+i.Code)
	}
	return out
}

// written records a proposal as the reaction loop does.
func (e *env) written(of string, number int) {
	e.t.Helper()
	data, _ := json.Marshal(proposalRecord{Repo: of, Issue: number})
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Type: events.ProposalWritten, Payload: data,
		Key: keyProposal + of + "/" + strconv.Itoa(number),
	}); err != nil {
		e.t.Fatal(err)
	}
}

// observed appends what the source says about the issue of a proposal.
func (e *env) observed(of string, number int, typ, key string) {
	e.t.Helper()
	ref := store.ItemRef{Repo: of, Number: number}
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: events.SourceGitHub, Type: typ, Key: of + "#" + strconv.Itoa(number) + "/" + key,
		Item: &ref, Payload: []byte(`{}`),
	}); err != nil {
		e.t.Fatal(err)
	}
}

func TestTheIntakeListsAReaderOnlyWhatTheyMaySee(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	const fresh = "GravionLabs/new"
	opts := readOptions()
	opts.RepoUsers[fresh] = "guest"
	var asked [][]string
	opts.Held = func(repos []string) ([]store.HeldIssue, []string) {
		asked = append(asked, repos)
		out, unread := []store.HeldIssue{}, []string{}
		for _, of := range repos {
			if of == fresh {
				unread = append(unread, of)
				continue
			}
			out = append(out, store.HeldIssue{Ref: store.ItemRef{Repo: of, Number: 7}, Title: "of " + of,
				CreatedAt: at.Add(-time.Hour), ReadAt: at, Code: store.IntakeNoMark})
		}
		return out, unread
	}
	e := newEnv(t, opts)
	e.worker("owner", "owner-box", 1, repo)
	e.worker("guest", "guest-box", 1, otherRepo)
	e.written(repo, 9)
	e.written(otherRepo, 9)
	e.written(fresh, 3)

	for name, tt := range map[string]struct {
		user           string
		all            bool
		issues, unread []string
	}{
		"owner": {user: "owner", unread: []string{},
			issues: []string{repo + "#7 no_mark", repo + "#9 proposal"}},
		"guest": {user: "guest", unread: []string{fresh},
			issues: []string{fresh + "#3 proposal", otherRepo + "#7 no_mark", otherRepo + "#9 proposal"}},
		"all": {user: "owner", all: true, unread: []string{fresh},
			issues: []string{fresh + "#3 proposal", otherRepo + "#7 no_mark", otherRepo + "#9 proposal",
				repo + "#7 no_mark", repo + "#9 proposal"}},
	} {
		got := e.intakeOf(e.readToken(tt.user, tt.all))
		slices.Sort(tt.issues)
		if !slices.Equal(intakeRefs(got), tt.issues) || !slices.Equal(got.UnreadRepos, tt.unread) {
			t.Errorf("%s: %v, unread %v", name, intakeRefs(got), got.UnreadRepos)
		}
		for _, i := range got.Issues {
			want := map[string]string{repo: "owner", otherRepo: "guest", fresh: "guest"}[i.Repo]
			if i.User != want {
				t.Errorf("%s: user of %+v", name, i)
			}
			if i.Code == store.IntakeNoMark && (i.Title != "of "+i.Repo || i.CreatedAt == nil ||
				!i.CreatedAt.Equal(at.Add(-time.Hour)) || !i.ReadAt.Equal(at)) {
				t.Errorf("%s: %+v", name, i)
			}
			// Nothing was read of a proposal: no title.
			if i.Code == store.IntakeProposal && (i.Title != "" || i.CreatedAt != nil || i.ReadAt.IsZero()) {
				t.Errorf("%s: %+v", name, i)
			}
		}
	}
}

// fixedUsers are repositories of which only some accept.
type fixedUsers struct {
	fixedRead
	accepted []string
}

func (f *fixedUsers) Accepted() []string { return f.accepted }

func TestARepositoryThatIsSwitchedOffHasNothingInTheIntake(t *testing.T) {
	t.Parallel()
	set := &fixedUsers{fixedRead: fixedRead{users: readOptions().RepoUsers}, accepted: []string{repo}}
	e := newEnv(t, Options{Repositories: func() ReadRepositories { return set }})
	e.worker("owner", "owner-box", 1, repo)
	e.written(repo, 9)
	e.written(otherRepo, 9)

	got := e.intakeOf(e.readToken("owner", true))

	if !slices.Equal(intakeRefs(got), []string{repo + "#9 proposal"}) || !slices.Equal(got.UnreadRepos, []string{repo}) {
		t.Errorf("%v, unread %v", intakeRefs(got), got.UnreadRepos)
	}
}

func TestAProposalLeavesTheIntake(t *testing.T) {
	t.Parallel()
	held := []store.HeldIssue{}
	seen := map[int]SeenProposal{}
	opts := readOptions()
	opts.Held = func([]string) ([]store.HeldIssue, []string) { return held, nil }
	opts.SeenProposal = func(_ string, number int) (SeenProposal, bool) {
		s, ok := seen[number]
		return s, ok
	}
	e := newEnv(t, opts)
	e.worker("owner", "owner-box", 1, repo)
	token := e.readToken("owner", false)
	refs := func() []string { return intakeRefs(e.intakeOf(token)) }
	for n := range 6 {
		e.written(repo, n+1)
	}

	// 1 is accepted, 2 accepted and withdrawn again, 3 closed as an item, 4
	// collected by a refine run, 5 held for a reason, 6 closed as the log of
	// the proposals says.
	e.observed(repo, 1, events.ItemAccepted, "accepted")
	e.observed(repo, 2, events.ItemAccepted, "accepted")
	e.observed(repo, 2, events.ItemWithdrawn, "withdrawn")
	e.observed(repo, 3, events.ItemClosed, "closed")
	seen[4] = SeenProposal{Refining: true}
	held = []store.HeldIssue{{Ref: store.ItemRef{Repo: repo, Number: 5}, Code: store.IntakeSkipped}}
	open := false
	data, _ := json.Marshal(proposalRecord{Repo: repo, Issue: 6, Open: &open})
	if _, _, err := e.store.AppendEvent(e.ctx, store.NewEvent{
		Source: store.SourceDispatcher, Type: events.ProposalState, Key: "state/6", Payload: data,
	}); err != nil {
		t.Fatal(err)
	}

	want := []string{repo + "#2 proposal", repo + "#5 skip_label"}
	if got := refs(); !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestTheIntakeNamesAProposalAsItWasLastRead(t *testing.T) {
	t.Parallel()
	p := newProposeEnv(t, ReactorOptions{}, RoutineOptions{})
	opts := readOptions()
	server, err := New(Options{Store: p.store, RepoUsers: opts.RepoUsers, SeenProposal: p.routineOpts.Seen.Of})
	if err != nil {
		t.Fatal(err)
	}
	of := func() protocol.ReadIntakeIssue {
		t.Helper()
		got, err := server.readIntake(p.ctx, store.Reader{All: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Issues) != 1 {
			t.Fatalf("%+v", got.Issues)
		}
		return got.Issues[0]
	}
	p.report(entryJSON("fault", "the lint check", "it fails", p.red("lint")))
	written := p.created(1)[0]
	if got := of(); got.Number != written.Number || got.Title != "" {
		t.Errorf("before the read: %+v", got)
	}

	p.clock.Advance(proposalStates)
	p.react()
	reads, writes := p.issues.reads, len(p.tracker.Writes())

	got := of()
	if got.Title != written.Title || got.CreatedAt == nil || !got.ReadAt.Equal(p.clock.Now()) {
		t.Errorf("after the read: %+v", got)
	}
	if p.issues.reads != reads || len(p.tracker.Writes()) != writes {
		t.Error("the intake asked the tracker")
	}
}

func TestTheIntakeIsOnTheWebListenerToo(t *testing.T) {
	t.Parallel()
	e := newPeopleEnv(t, Options{})
	e.written(repo, 9)
	e.written(otherRepo, 9)
	token := e.issuer.Token("a-owner", e.clock.Now(), map[string]any{"roles": []string{}})

	resp, body := e.request(http.MethodGet, protocol.PathIntake, "Bearer "+token)
	got := decodeIntake(t, resp.StatusCode, body)

	if !slices.Equal(intakeRefs(got), []string{repo + "#9 proposal"}) || !slices.Equal(got.UnreadRepos, []string{repo}) {
		t.Errorf("%v, unread %v", intakeRefs(got), got.UnreadRepos)
	}
}
