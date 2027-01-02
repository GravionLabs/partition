package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/report"
	"github.com/GravionLabs/partition/internal/store"
)

// Texts no report must hold.
const (
	secretFinding = "SECRET-FINDING-TEXT"
	secretReason  = "SECRET-HANDOVER-REASON"
)

func reportPath(since, until time.Time, repo string) string {
	q := url.Values{"since": {since.Format(time.RFC3339)}, "until": {until.Format(time.RFC3339)}}
	if repo != "" {
		q.Set("repo", repo)
	}
	return protocol.PathReport + "?" + q.Encode()
}

// reportWorld is a dispatcher with a worker of each of two users.
type reportWorld struct {
	*env
	workers map[string]int64
	keys    int
}

func newReportWorld(t *testing.T) *reportWorld {
	t.Helper()
	return reportWorldOn(newEnv(t, readOptions()))
}

// reportWorldOn gives the users of the report world and their workers to e.
func reportWorldOn(e *env) *reportWorld {
	e.t.Helper()
	w := &reportWorld{env: e, workers: map[string]int64{}}
	for user, name := range map[string]string{"owner": repo, "guest": otherRepo} {
		w.must(w.store.CreateUser(w.ctx, user))
		w.must(w.store.GrantRepo(w.ctx, user, name))
		token, err := w.store.CreateToken(w.ctx, user, "laptop")
		w.must(err)
		id, err := w.store.Authenticate(w.ctx, token)
		w.must(err)
		w.workers[user] = id.WorkerID
		w.must(w.store.RegisterWorker(w.ctx, id.WorkerID, store.Registration{
			Harnesses: []protocol.Harness{{Harness: "claude", Accounts: []string{"personal"}}}, Slots: 2,
		}))
	}
	return w
}

func (w *reportWorld) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

// add appends an event, of an item unless ref is nil.
func (w *reportWorld) add(ref *store.ItemRef, source, typ, payload string) {
	w.t.Helper()
	w.keys++
	_, _, err := w.store.AppendEvent(w.ctx, store.NewEvent{
		Source: source, Key: fmt.Sprintf("report/%d", w.keys), Type: typ, Item: ref, Payload: []byte(payload),
	})
	w.must(err)
	w.clock.Advance(time.Minute)
}

func (w *reportWorld) accept(ref store.ItemRef) {
	w.t.Helper()
	w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
		return w.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: "default", FlowVersion: latestDefault, Step: flow.StepImplement})
	}))
	w.add(&ref, events.SourceGitHub, events.ItemAccepted, `{"number":1}`)
}

func (w *reportWorld) step(ref store.ItemRef, to string) {
	w.t.Helper()
	w.add(&ref, store.SourceDispatcher, flow.EventStepChanged, `{"to":"`+to+`"}`)
}

// claim queues a job of an item and leases it to the worker of the user.
func (w *reportWorld) claim(user string, ref store.ItemRef, role string) *store.ClaimedJob {
	w.t.Helper()
	w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
		_, err := w.store.EnqueueJob(ctx, tx, store.JobSpec{User: user, Item: ref, Session: protocol.Session{
			Role: role, Tier: "standard", Harness: "claude", Prompt: "p", Base: "main", Ref: "main",
		}})
		return err
	}))
	job, err := w.store.ClaimJob(w.ctx, w.workers[user], store.Capabilities{FreeSlots: 2})
	w.must(err)
	if job == nil {
		w.t.Fatal("no job")
	}
	return job
}

// end completes a session after a minute; a negative cost is not known.
func (w *reportWorld) end(job *store.ClaimedJob, outcome protocol.Outcome, cost float64, result string) {
	w.t.Helper()
	w.clock.Advance(time.Minute)
	c := store.Completion{Outcome: outcome, Summary: "s"}
	if cost >= 0 {
		c.Usage = &protocol.Usage{CostUSD: &cost}
	}
	if result != "" {
		c.Result = []byte(result)
	}
	// The worker is that of the lease, one for each user.
	w.must(w.store.Complete(w.ctx, w.workers[job.User], job.LeaseRef, c))
}

// session runs a successful session.
func (w *reportWorld) session(user string, ref store.ItemRef, role string, cost float64, result string) {
	w.t.Helper()
	w.end(w.claim(user, ref, role), protocol.OutcomeSucceeded, cost, result)
}

func (w *reportWorld) handover(ref store.ItemRef, code string) {
	w.t.Helper()
	w.step(ref, flow.StepHandover)
	if code != "" {
		code = `,"code":"` + code + `"`
	}
	w.add(&ref, store.SourceDispatcher, events.TrackerWrite,
		`{"action":{"kind":"handover","reason":"`+secretReason+`"`+code+`}}`)
}

// repoData appends a red base, a flaky check and the bug issues of a
// repository: one caused by the item cause and one without a cause.
func (w *reportWorld) repoData(name string, cause, issue int) {
	w.t.Helper()
	w.add(nil, events.SourceGitHub, events.BaseRed, `{"repo":"`+name+`"}`)
	w.add(nil, events.SourceGitHub, events.BaseGreen, `{"repo":"`+name+`"}`)
	data, err := json.Marshal(events.FlakyCheck{Repo: name, Check: "verify of " + name, Commit: "abc", FailedAt: w.clock.Now()})
	w.must(err)
	w.add(nil, events.SourceGitHub, events.CheckFlaky, string(data))
	for i, item := range []int{cause, 0} {
		data, err := json.Marshal(events.Defect{Repo: name, Issue: issue + i, Item: item, CreatedAt: w.clock.Now()})
		w.must(err)
		w.add(nil, events.SourceGitHub, events.DefectReported, string(data))
	}
}

var (
	ownMerged, ownHandedOver = store.ItemRef{Repo: repo, Number: 1}, store.ItemRef{Repo: repo, Number: 2}
	othersMerged             = store.ItemRef{Repo: otherRepo, Number: 3}
	othersHandedOver         = store.ItemRef{Repo: otherRepo, Number: 4}
)

// scenario gives owner a merged and a handed-over item and guest the same with
// other figures.
func (w *reportWorld) scenario() {
	w.t.Helper()
	finding := `{"verdict":"changes_requested","commit":"abc","findings":[{"kind":"test-missing","path":"a.go","text":"` +
		secretFinding + `"}]}`
	w.accept(ownMerged)
	w.session("owner", ownMerged, flow.RoleImplement, 1, `{"number":11,"head_commit":"abc"}`)
	w.session("owner", ownMerged, flow.RoleReview, 0.5, finding)
	w.session("owner", ownMerged, flow.RoleReview, -1, `{"verdict":"approve","commit":"abc"}`)
	w.add(&ownMerged, store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(ownMerged, flow.StepMerged)
	w.accept(ownHandedOver)
	w.handover(ownHandedOver, "merge_failed")

	w.accept(othersMerged)
	w.session("guest", othersMerged, flow.RoleImplement, 7, `{"number":13,"head_commit":"abc"}`)
	w.session("guest", othersMerged, flow.RoleReview, 2, `{"verdict":"approve","commit":"abc"}`)
	w.add(&othersMerged, store.SourceDispatcher, flow.EventPullRead, `{"conflict":true}`)
	w.add(&othersMerged, store.SourceDispatcher, flow.EventMergeDone, `{}`)
	w.step(othersMerged, flow.StepMerged)
	w.accept(othersHandedOver)
	w.handover(othersHandedOver, "")

	w.repoData(repo, 1, 100)
	w.repoData(otherRepo, 3, 200)
}

// disturbances adds to the scenario what it lacks, so that every count has data
// and the counts differ: two merges by hand, three reverted items, six repairs
// of which four gave the item back, seven stopped sessions, nine lost leases
// and three more faults of one item.
func (w *reportWorld) disturbances() {
	w.t.Helper()
	number := 10
	item := func() store.ItemRef {
		number++
		ref := store.ItemRef{Repo: repo, Number: number}
		w.accept(ref)
		return ref
	}
	for range 2 {
		w.step(item(), flow.StepMerged)
	}
	for range 3 {
		ref := item()
		w.add(&ref, store.SourceDispatcher, flow.EventMergeDone, `{}`)
		w.step(ref, flow.StepMerged)
		w.add(&ref, store.SourceDispatcher, events.ItemReverted, `{"pull":1,"revert_pull":2}`)
	}
	ref := item()
	for i := range 6 {
		to := flow.StepReview
		if i >= 4 {
			to = flow.StepHandover
		}
		w.session("owner", ref, flow.RoleRepair, 1, "")
		w.add(&ref, store.SourceDispatcher, flow.EventStepChanged, `{"from":"repair","to":"`+to+`"}`)
	}
	for range 7 {
		w.end(w.claim("owner", ref, flow.RoleImplement), protocol.OutcomeCancelled, -1, "")
	}
	for range 9 {
		w.claim("owner", ref, flow.RoleImplement)
		w.clock.Advance(time.Hour)
		_, err := w.store.ExpireLeases(w.ctx, w.clock.Now())
		w.must(err)
	}
	for i := range 3 {
		data, err := json.Marshal(events.Defect{Repo: repo, Issue: 300 + i, Item: 1, CreatedAt: w.clock.Now()})
		w.must(err)
		w.add(nil, events.SourceGitHub, events.DefectReported, string(data))
	}
}

// report asks for the report of the day of the scenario.
func (w *reportWorld) report(token, name string) (protocol.ReadReport, string) {
	w.t.Helper()
	resp := get(w.t, w.ctx, w.http.Client(), w.http.URL+reportPath(start, start.Add(24*time.Hour), name), token)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		w.t.Fatalf("report: %d %s %v", resp.StatusCode, body, err)
	}
	if err := protocol.ValidateReadReport(body); err != nil {
		w.t.Fatalf("%v\n%s", err, body)
	}
	var out protocol.ReadReport
	w.must(json.Unmarshal(body, &out))
	return out, string(body)
}

func number(f *float64) float64 {
	if f == nil {
		return -1
	}
	return *f
}

func TestTheReportHasTheCountsRatesAndItemsOfWhatTheReaderMaySee(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	w.scenario()

	got, body := w.report(w.readToken("owner", false), "")
	for name, count := range map[string][2]int{
		"merged": {got.Merged, 1}, "handovers": {got.Handovers, 1}, "conflicts": {got.Conflicts, 0},
		"faults": {got.FaultsAfterMerge, 1}, "fault list": {len(got.Faults), 1},
		"without cause": {len(got.WithoutCause), 1}, "unknown causes": {len(got.UnknownCauses), 0},
		"bases": {len(got.Bases), 1}, "flaky": {len(got.FlakyChecks), 1}, "items": {len(got.Items), 2},
	} {
		if count[0] != count[1] {
			t.Errorf("owner, %s: %d, want %d", name, count[0], count[1])
		}
	}
	if strings.Contains(body, otherRepo) {
		t.Errorf("owner sees a repository of another user: %s", body)
	}
	r := got.Rates
	if number(r.FirstRoundApprovalShare) != 0 || r.FirstRoundReviews != 1 || number(r.ReviewRoundsPerItem) != 1 ||
		number(r.HandoverRate) != 0.5 || number(r.FaultsPerMergedItem) != 1 || number(r.CostPerMergedItemUSD) != 1.5 ||
		r.CostSessions != (protocol.ReadCoverage{Known: 2, Sessions: 3}) ||
		!reflect.DeepEqual(r.HandoverCodes, []protocol.ReadReportCode{{Code: "merge_failed", Count: 1}}) ||
		!reflect.DeepEqual(r.NewFindings, []protocol.ReadReportKind{{Kind: "test-missing", PerMergedItem: 1}}) {
		t.Errorf("owner, rates: %s", body)
	}
	first := got.Items[0]
	if first.Number != 1 || first.Outcome != report.Merged || first.LeadSeconds == nil || first.CostUSD == nil ||
		*first.CostUSD != 1.5 || first.SessionsWithoutCost != 1 || first.ReviewRounds != 2 ||
		!reflect.DeepEqual(first.Sessions, map[string]int{flow.RoleImplement: 1, flow.RoleReview: 2}) {
		t.Errorf("owner, item: %+v", first)
	}
	if other := got.Items[1]; other.Outcome != report.HandedOver || other.LeadSeconds != nil || other.CostUSD != nil {
		t.Errorf("owner, item handed over: %+v", other)
	}

	got, body = w.report(w.readToken("guest", false), "")
	if got.Merged != 1 || got.Conflicts != 1 || len(got.Items) != 2 || len(got.Faults) != 1 || len(got.Bases) != 1 ||
		len(got.FlakyChecks) != 1 || len(got.WithoutCause) != 1 || strings.Contains(body, repo) {
		t.Errorf("guest: %s", body)
	}
	if number(got.Rates.FirstRoundApprovalShare) != 1 || number(got.Rates.CostPerMergedItemUSD) != 9 ||
		!reflect.DeepEqual(got.Rates.HandoverCodes, []protocol.ReadReportCode{{Code: "unknown", Count: 1}}) ||
		len(got.Rates.NewFindings) != 0 || number(got.Rates.ConflictsPerMerged) != 1 {
		t.Errorf("guest, rates: %s", body)
	}
	// A repository of another user has nothing for them.
	got, body = w.report(w.readToken("guest", false), repo)
	if got.Merged != 0 || len(got.Items)+len(got.Bases)+len(got.FlakyChecks)+len(got.Faults)+
		len(got.WithoutCause)+len(got.UnknownCauses) != 0 {
		t.Errorf("guest, a repository of another: %s", body)
	}
	// Without a merged item there is nothing to divide by.
	if !strings.Contains(body, `"conflicts_per_merged_item":null`) {
		t.Errorf("conflicts per merged item without a merged item: %s", body)
	}

	for _, secret := range []string{secretFinding, secretReason} {
		if _, all := w.report(w.readToken("guest", true), ""); strings.Contains(all, secret) {
			t.Errorf("the report has %s: %s", secret, all)
		}
	}
}

// commandReport is what partition report --format json writes, by its names.
type commandReport struct {
	Totals struct {
		Merged       int `json:"merged"`
		MergedByHand int `json:"merged_by_hand"`
		Reverted     int `json:"reverted"`
		Handovers    int `json:"handovers"`
		Conflicts    int `json:"conflicts"`
		Repairs      struct {
			Sessions int `json:"sessions"`
			GaveBack int `json:"gave_back"`
		} `json:"repairs"`
		Stopped     int `json:"stopped_sessions"`
		LeaseLosses int `json:"lease_losses"`

		ConflictsPerMerged *float64 `json:"conflicts_per_merged_item"`
	} `json:"totals"`
	Defects struct {
		Faults         int                      `json:"faults"`
		List           []protocol.ReadReportBug `json:"list"`
		PerMergedItem  *float64                 `json:"faults_per_merged_item"`
		ItemsWithFault int                      `json:"items_with_fault"`
		Median         *int64                   `json:"median_merge_to_report_seconds"`
	} `json:"defects"`
	Bases []protocol.ReadReportBase  `json:"bases"`
	Flaky []protocol.ReadReportFlaky `json:"flaky_checks"`
	Rates protocol.ReadReportRates   `json:"rates"`
	Items []struct {
		Number  int    `json:"number"`
		Outcome string `json:"outcome"`
		Lead    *int64 `json:"lead_seconds"`
		Rounds  int    `json:"review_rounds"`
		Cost    struct {
			USD     *float64 `json:"usd"`
			Unknown int      `json:"sessions_without_cost"`
		} `json:"cost"`
	} `json:"items"`
}

func TestWhoSeesAllGetsTheNumbersOfTheCommand(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	w.scenario()
	w.disturbances()
	token := w.readToken("owner", true)
	all, body := w.report(token, "")
	if a, b := []int{all.Merged, all.MergedByHand, all.Reverted, all.RepairSessions, all.RepairsGaveBack,
		all.StoppedSessions, all.LeaseLosses, all.FaultsAfterMerge, all.ItemsWithFault},
		[]int{2, 2, 3, 6, 4, 7, 9, 5, 2}; !slices.Equal(a, b) || all.MedianMergeToReportSeconds == nil {
		t.Errorf("counts %v, want %v: %s", a, b, body)
	}
	for _, name := range []string{"", otherRepo} {
		got, body := w.report(token, name)
		read, err := report.Read(w.ctx, w.store, start, start.Add(24*time.Hour), name)
		w.must(err)
		data, err := json.Marshal(read)
		w.must(err)
		var want commandReport
		w.must(json.Unmarshal(data, &want))

		x := want.Totals
		// The command has this figure among the totals, the read side under the rates.
		want.Rates.ConflictsPerMerged = x.ConflictsPerMerged
		if a, b := []int{got.Merged, got.MergedByHand, got.Reverted, got.Handovers, got.Conflicts, got.RepairSessions,
			got.RepairsGaveBack, got.StoppedSessions, got.LeaseLosses, got.FaultsAfterMerge},
			[]int{x.Merged, x.MergedByHand, x.Reverted, x.Handovers, x.Conflicts, x.Repairs.Sessions,
				x.Repairs.GaveBack, x.Stopped, x.LeaseLosses, want.Defects.Faults}; !reflect.DeepEqual(a, b) || got.Merged == 0 {
			t.Errorf("%q: counts %v, want %v", name, a, b)
		}
		if !reflect.DeepEqual(got.Rates, want.Rates) || !reflect.DeepEqual(got.Bases, want.Bases) ||
			!reflect.DeepEqual(got.FlakyChecks, want.Flaky) || !reflect.DeepEqual(got.Faults, want.Defects.List) ||
			number(got.Rates.FaultsPerMergedItem) != number(want.Defects.PerMergedItem) ||
			got.ItemsWithFault != want.Defects.ItemsWithFault ||
			!reflect.DeepEqual(got.MedianMergeToReportSeconds, want.Defects.Median) {
			t.Errorf("%q: %s\nwant %s", name, body, data)
		}
		// The items of each count are told apart by their own fields.
		var merged, byHand, reverted, handovers, conflicts, lost int
		for _, i := range got.Items {
			switch {
			case i.MergedAt == nil:
			case i.Outcome == report.Merged:
				merged++
			case i.Outcome == report.MergedByHand:
				byHand++
			default:
				t.Errorf("%q: %+v has a merge", name, i)
			}
			if i.Reverted {
				reverted++
			}
			handovers += len(i.HandedOverAt)
			conflicts += i.Conflicts
			lost += i.LeaseLosses
		}
		if a, b := []int{merged, byHand, reverted, handovers, conflicts, lost},
			[]int{got.Merged, got.MergedByHand, got.Reverted, got.Handovers, got.Conflicts, got.LeaseLosses}; !slices.Equal(a, b) {
			t.Errorf("%q: the items add up to %v, the counts are %v", name, a, b)
		}
		if len(got.Items) != len(want.Items) {
			t.Fatalf("%q: %d items, want %d", name, len(got.Items), len(want.Items))
		}
		for i, item := range want.Items {
			g := got.Items[i]
			if g.Number != item.Number || g.Outcome != item.Outcome || !reflect.DeepEqual(g.LeadSeconds, item.Lead) ||
				g.ReviewRounds != item.Rounds || !reflect.DeepEqual(g.CostUSD, item.Cost.USD) ||
				g.SessionsWithoutCost != item.Cost.Unknown {
				t.Errorf("%q: item %+v, want %+v", name, g, item)
			}
		}
	}
}

// A bug issue names an item whose merge is taken back and which is merged again
// later: the time counts from the last merge and is negative.
func TestTheTimeFromMergeToReportCanBeNegative(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	w.accept(ownMerged)
	merge := func() {
		w.add(&ownMerged, store.SourceDispatcher, flow.EventMergeDone, `{}`)
		w.step(ownMerged, flow.StepMerged)
	}
	merge()
	data, err := json.Marshal(events.Defect{Repo: repo, Issue: 100, Item: ownMerged.Number, CreatedAt: w.clock.Now()})
	w.must(err)
	w.add(nil, events.SourceGitHub, events.DefectReported, string(data))
	w.add(&ownMerged, store.SourceDispatcher, events.ItemReverted, `{"pull":1,"revert_pull":2}`)
	w.accept(ownMerged)
	merge()

	got, body := w.report(w.readToken("owner", false), "")
	if got.MedianMergeToReportSeconds == nil || *got.MedianMergeToReportSeconds >= 0 || len(got.Faults) != 1 ||
		got.Faults[0].MergeToReportSeconds == nil || *got.Faults[0].MergeToReportSeconds >= 0 {
		t.Errorf("report: %s", body)
	}
}

func TestAFigureOfTheReportWithoutDataIsNull(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	_, body := w.report(w.readToken("owner", true), "")
	for _, field := range []string{
		"median_merge_to_report_seconds", "first_round_approval_share", "review_rounds_per_item",
		"new_findings_per_merged_item", "handover_rate", "faults_per_merged_item", "cost_usd_per_merged_item",
		"conflicts_per_merged_item",
	} {
		if !strings.Contains(body, `"`+field+`":null`) {
			t.Errorf("%s is not null: %s", field, body)
		}
	}
}

func TestAPeriodOfTheReportIsAtMost31Days(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	token := w.readToken("owner", false)
	for path, want := range map[string]int{
		reportPath(start, start.Add(90*24*time.Hour), ""):                       http.StatusOK,
		reportPath(start, start.Add(90*24*time.Hour+time.Hour), ""):             http.StatusOK,
		reportPath(start, start.Add(90*24*time.Hour+time.Hour+time.Second), ""): http.StatusBadRequest,
		reportPath(start, start, ""):                                            http.StatusBadRequest,
		protocol.PathReport:                                                     http.StatusBadRequest,
		protocol.PathReport + "?since=2030-01-01&until=2030-01-02":              http.StatusBadRequest,
	} {
		resp := get(t, w.ctx, w.http.Client(), w.http.URL+path, token)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", path, resp.StatusCode, want)
		}
	}
	resp := get(t, w.ctx, w.http.Client(), w.http.URL+reportPath(start, start.Add(time.Hour), ""), "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a token: %d", resp.StatusCode)
	}
}

func TestALinkedPersonReadsTheirReport(t *testing.T) {
	t.Parallel()
	e := newWebEnv(t)
	if err := e.store.CreateUser(e.ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := e.store.LinkAccount(e.ctx, "alice", "account-1"); err != nil {
		t.Fatal(err)
	}
	path := reportPath(start, start.Add(time.Hour), "")
	resp, body := e.request(http.MethodGet, path, "Bearer "+e.issuer.Token("account-1", e.clock.Now(), nil))
	if resp.StatusCode != http.StatusOK || protocol.ValidateReadReport([]byte(body)) != nil {
		t.Errorf("report: %d %s", resp.StatusCode, body)
	}
	resp, body = e.request(http.MethodGet, path, "Bearer "+e.issuer.Token("account-2", e.clock.Now(), nil))
	if resp.StatusCode == http.StatusOK {
		t.Errorf("a person without a link: %s", body)
	}
}

func TestRequestsForOneReportReadTheLogOnce(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	var reads atomic.Int32
	readPeriod := w.server.figures.readPeriod
	w.server.figures.readPeriod = func(ctx context.Context, reader store.Reader, users map[string]string,
		since, until, now time.Time, name string) (*report.Period, error) {
		reads.Add(1)
		// The others come while this one reads.
		time.Sleep(200 * time.Millisecond)
		return readPeriod(ctx, reader, users, since, until, now, name)
	}
	token := w.readToken("owner", false)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			resp := get(t, w.ctx, w.http.Client(), w.http.URL+reportPath(start, start.Add(time.Hour), ""), token)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status %d", resp.StatusCode)
			}
		})
	}
	wg.Wait()
	if n := reads.Load(); n != 1 {
		t.Errorf("read %d times, want 1", n)
	}
}

// A merge and a handover of before the period are not listed as those of it.
func TestAnItemOfTheReportNamesTheMergeAndTheHandoversOfThePeriod(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	w.accept(ownMerged)
	w.add(&ownMerged, store.SourceDispatcher, flow.EventMergeDone, `{}`)
	merged := w.clock.Now()
	w.step(ownMerged, flow.StepMerged)
	w.accept(ownHandedOver)
	handedOver := w.clock.Now()
	w.handover(ownHandedOver, "merge_failed")
	token := w.readToken("owner", true)

	got, body := w.report(token, "")
	if len(got.Items) != 2 || got.Items[0].MergedAt == nil || !got.Items[0].MergedAt.Equal(merged) ||
		len(got.Items[0].HandedOverAt) != 0 || got.Items[1].MergedAt != nil || len(got.Items[1].HandedOverAt) != 1 ||
		!got.Items[1].HandedOverAt[0].Equal(handedOver) {
		t.Errorf("report: %s", body)
	}

	// A session after the merge keeps the merged item in a later period.
	later := w.clock.Now().Add(time.Hour)
	w.clock.Advance(2 * time.Hour)
	w.session("owner", ownMerged, flow.RoleReview, 1, `{"verdict":"approve","commit":"abc"}`)
	resp := get(t, w.ctx, w.http.Client(), w.http.URL+reportPath(later, later.Add(24*time.Hour), ""), token)
	defer resp.Body.Close()
	var after protocol.ReadReport
	w.must(json.NewDecoder(resp.Body).Decode(&after))
	for _, i := range after.Items {
		if i.MergedAt != nil || len(i.HandedOverAt) != 0 {
			t.Errorf("a later period: %+v", i)
		}
	}
	if len(after.Items) == 0 {
		t.Error("a later period has no item")
	}
}

func TestTheReportHasTheEndedReleasesTheReaderSees(t *testing.T) {
	t.Parallel()
	w := newReportWorld(t)
	release := func(name string, number int, to string) {
		ref := store.ItemRef{Repo: name, Number: number, Kind: store.KindRelease}
		w.add(&ref, store.SourceDispatcher, flow.EventReleaseRequested, `{}`)
		w.clock.Advance(time.Minute)
		w.add(&ref, store.SourceDispatcher, flow.EventStepChanged, `{"to":"`+to+`"}`)
		state := `{}`
		if to == flow.StepReleased {
			state = `{"version":"v1.0.0","release_url":"https://example.test/v1.0.0"}`
		}
		w.must(w.store.InTx(w.ctx, func(ctx context.Context, tx store.Tx) error {
			return w.store.PutItem(ctx, tx, store.Item{Ref: ref, FlowName: flow.NameRelease, FlowVersion: 1, Step: to,
				State: []byte(state)})
		}))
	}
	release(repo, 1, flow.StepReleased)
	release(repo, 2, flow.StepFailed)
	release(repo, 3, flow.StepBuilding)
	release("GravionLabs/elsewhere", 4, flow.StepReleased)

	all := w.readToken("owner", true)
	got, _ := w.report(all, "")
	if f := got.ReleaseFigures; f.Released != 2 || f.Failed != 1 || number(f.SuccessRate) != 2.0/3 ||
		f.MedianLeadSeconds == nil || *f.MedianLeadSeconds != 120 {
		t.Errorf("all: %+v", f)
	}
	if len(got.Releases) != 3 || got.Releases[0].Number != 4 || got.Releases[1].Number != 2 ||
		got.Releases[1].Step != flow.StepFailed || got.Releases[1].URL != "" {
		t.Fatalf("all, the newest first: %+v", got.Releases)
	}
	if r := got.Releases[2]; r.Repo != repo || r.Number != 1 || r.Version != "v1.0.0" || r.DurationSeconds != 120 ||
		r.EndedAt.Sub(r.RequestedAt) != 2*time.Minute || r.URL != "https://example.test/v1.0.0" {
		t.Errorf("released: %+v", r)
	}

	// Who does not see all gets those of their repositories only. A new token
	// of the same name takes the place of the old one.
	got, _ = w.report(w.readToken("owner", false), "")
	if len(got.Releases) != 2 || got.ReleaseFigures.Released != 1 || got.ReleaseFigures.Failed != 1 {
		t.Errorf("own: %+v %+v", got.ReleaseFigures, got.Releases)
	}
	all = w.readToken("owner", true)
	got, _ = w.report(all, "GravionLabs/elsewhere")
	if len(got.Releases) != 1 || got.ReleaseFigures.Released != 1 || got.ReleaseFigures.Failed != 0 {
		t.Errorf("repo: %+v %+v", got.ReleaseFigures, got.Releases)
	}

	// The figures are those of the command.
	for _, name := range []string{"", repo} {
		got, _ = w.report(all, name)
		command, err := report.Read(w.ctx, w.store, start, start.Add(24*time.Hour), name)
		w.must(err)
		want := command.ReleaseFigures
		if f := got.ReleaseFigures; f.Released != want.Released || f.Failed != want.Failed || f.Stopped != want.Stopped ||
			f.Empty != want.Empty || number(f.SuccessRate) != number(want.SuccessRate) ||
			*f.MedianLeadSeconds != int64(time.Duration(*want.MedianLead).Seconds()) {
			t.Errorf("%q: %+v, the command has %+v", name, f, want)
		}
	}
}
