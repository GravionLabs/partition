package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// secretToken stands for a token no output may hold.
const secretToken = "ptr_SECRET-do-not-print"

func tokenFileWith(t *testing.T, token string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "read-token")
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func runStatus(t *testing.T, url, tokenFile, fingerprint string, more ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args := append([]string{"status", "--dispatcher", url, "--token-file", tokenFile, "--fingerprint", fingerprint}, more...)
	code := run(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

// inOrder checks that the parts appear one after the other.
func inOrder(t *testing.T, text string, parts ...string) {
	t.Helper()
	rest := text
	for _, part := range parts {
		_, after, found := strings.Cut(rest, part)
		if !found {
			t.Fatalf("%q is missing or out of order in:\n%s", part, text)
		}
		rest = after
	}
}

func TestStatusChecksItsArguments(t *testing.T) {
	t.Parallel()
	file := tokenFileWith(t, secretToken)
	good := "sha256:" + strings.Repeat("0", 64)
	open := filepath.Join(t.TempDir(), "open")
	if err := os.WriteFile(open, []byte(secretToken), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		args []string
		code int
		want string
	}{
		"nothing":                 {[]string{"status"}, 2, "usage: partition status"},
		"an argument":             {[]string{"status", "--dispatcher", "https://x", "--token-file", file, "--fingerprint", good, "more"}, 2, "usage: partition status"},
		"fingerprint":             {[]string{"status", "--dispatcher", "https://x", "--token-file", file, "--fingerprint", secretToken}, 2, "--fingerprint must be"},
		"kept and json":           {[]string{"status", "--dispatcher", "https://x", "--token-file", file, "--fingerprint", good, "--kept", "--json"}, 2, "usage: partition status"},
		"repository":              {[]string{"status", "--dispatcher", "https://x", "--token-file", file, "--fingerprint", good, "--repo", "partition"}, 2, "--repo must be"},
		"token as the token file": {[]string{"status", "--dispatcher", "https://x", "--token-file", secretToken, "--fingerprint", good}, 1, "token file: stat: "},
		"token mode":              {[]string{"status", "--dispatcher", "https://x", "--token-file", open, "--fingerprint", good}, 1, "it must have 0600"},
		"no https":                {[]string{"status", "--dispatcher", "http://x", "--token-file", file, "--fingerprint", good}, 1, "not an https URL"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(tt.args, &stdout, &stderr); code != tt.code || !strings.Contains(stderr.String(), tt.want) {
			t.Errorf("%s: %d %q, want %d %q", name, code, stderr.String(), tt.code, tt.want)
		}
		if strings.Contains(stdout.String()+stderr.String(), "SECRET") {
			t.Errorf("%s: the token is in %q", name, stderr.String())
		}
	}
}

func TestStatusNamesTheCauseOfAFailure(t *testing.T) {
	t.Parallel()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// An answer that echoes the token must not reach the terminal.
		status := http.StatusUnauthorized
		if strings.HasPrefix(r.URL.Path, "/broken/") {
			status = http.StatusBadGateway
		}
		http.Error(w, "\x1b[2Junknown token "+r.Header.Get("Authorization"), status)
	}))
	defer server.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := "https://" + listener.Addr().String()
	listener.Close()

	file := tokenFileWith(t, secretToken)
	pin := dispatcher.Fingerprint(server.Certificate().Raw)
	for name, tt := range map[string]struct{ url, pin, want string }{
		"unreachable": {gone, pin, "cannot reach the dispatcher"},
		"fingerprint": {server.URL, "sha256:" + strings.Repeat("0", 64), "wrong fingerprint"},
		"token":       {server.URL, pin, "refused the token (401: [2Junknown token Bearer [token])"},
		"status":      {server.URL + "/broken", pin, "answered 502"},
	} {
		code, stdout, stderr := runStatus(t, tt.url, file, tt.pin)
		if code != 1 || !strings.Contains(stderr, tt.want) || stdout != "" {
			t.Errorf("%s: %d %q %q, want %q", name, code, stdout, stderr, tt.want)
		}
		if strings.Contains(stderr, "SECRET") || strings.Contains(stderr, "\x1b") {
			t.Errorf("%s: %q", name, stderr)
		}
	}
}

func TestPrintStatus(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	at := func(age time.Duration) *time.Time { v := now.Add(-age); return &v }
	state := protocol.ReadState{
		ReadAt:       now,
		ReadVersions: protocol.ReadVersions{DispatcherVersion: "0.3.0"},
		Workers: []protocol.ReadWorker{
			{User: "owner", Name: "server", Version: "0.2.0\x1b[2J", VersionDiffers: true, Tags: []string{"linux"}, Slots: 2, Used: 1, Free: 1, LastSeen: at(2 * time.Minute),
				KeptWorktrees: new(2), KeptBytes: new(int64(1_400_000_000))},
			{User: "owner", Name: "mac", Version: "0.3.0", Slots: 1, Free: 1, LastSeen: at(2*time.Minute + time.Second),
				KeptWorktrees: new(0), KeptBytes: new(int64(0)),
				AccountsAtLimit: []protocol.LimitAccount{{Harness: "claude", Account: "personal", ResetsAt: at(-time.Hour)}}},
			{User: "owner", Name: "new"},
		},
		Items: []protocol.ReadItem{
			{Repo: "o/r", Number: 1, Step: "handover", HandoverReason: "the budget\nis used up", Title: "Fix\x1b[2J it"},
			{Repo: "o/r", Number: 2, Step: "implement", Title: "Add the thing"},
			{Repo: "o/r", Number: 3, Step: "review", Title: "Name the other"},
			{Repo: "o/r", Number: 4, Step: "checks"},
			{Repo: "o/r", Number: 5, Step: "merged"},
			{Repo: "o/r", Number: 6, Step: "handover", HandoverReason: "was stuck", Inactive: protocol.InactiveWithdrawn},
			{Repo: "o/old", Number: 7, Step: "new", Inactive: protocol.InactiveRepo},
			{Repo: "o/r", Number: 8, Step: "closed"},
			{Repo: "o/r", Number: 9, Step: "done"},
		},
		WaitingJobs: []protocol.ReadWaitingJob{{Repo: "o/r", Number: 3, Role: "review", Since: *at(time.Minute),
			Reason: protocol.WaitNoFreeSlot, RepairsRedBase: true}},
		Leases: []protocol.ReadLease{{Repo: "o/r", Number: 2, Role: "implement", User: "owner", Worker: "server", Since: *at(5 * time.Minute)}},
	}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(),
		"Dispatcher: version 0.3.0",
		"Handed over (1)", "o/r#1", "the budget is used up", "Fix[2J it",
		"Running (1)", "o/r#2", "implement", "owner/server", "since 2026-12-22 11:55Z (5m0s ago)", "Add the thing",
		"Waiting (2)", "o/r#3", "review", "review session waits for a worker", ": no_free_slot, ahead: it repairs a red base", "Name the other", "o/r#4", "checks",
		"Workers (3)", "owner/server", "version 0.2.0[2J  DIFFERS", "tags linux", "slots 1 used, 1 free", "(2m0s ago)", "kept worktrees: 2, 1.4 GB",
		"owner/mac", "version 0.3.0", "SILENT", "at limit: claude/personal until 2026-12-22 13:00Z",
		"owner/new", "version unknown", "never seen  SILENT",
		"Merged items: 1", "Closed or taken back: 4")
	if strings.Contains(out.String(), "o/r#6") || strings.Contains(out.String(), "o/r#8") || strings.Contains(out.String(), "o/old#7") ||
		strings.Contains(out.String(), "o/r#9") {
		t.Errorf("an inactive item is listed:\n%s", out.String())
	}
	if strings.Count(out.String(), "kept worktrees") != 1 {
		t.Errorf("a worker without kept worktrees names them:\n%s", out.String())
	}
	if strings.Count(out.String(), "DIFFERS") != 1 || strings.Count(out.String(), "SILENT") != 2 || strings.Contains(out.String(), "o/r#5") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestStatusAgainstTheDispatcher(t *testing.T) {
	t.Parallel()
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	server, err := dispatcher.New(dispatcher.Options{Store: s})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(server.Handler())
	t.Cleanup(ts.Close)
	pin := dispatcher.Fingerprint(ts.Certificate().Raw)

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.CreateUser(ctx, "owner"))
	for _, repo := range []string{"GravionLabs/partition", "GravionLabs/other"} {
		must(s.GrantRepo(ctx, "owner", repo))
	}
	workerToken, err := s.CreateToken(ctx, "owner", "server")
	must(err)
	// The worker registers and takes the job of item 2, as partition worker does.
	post := func(path string, message protocol.Message, into any) {
		t.Helper()
		body, err := protocol.Encode(message)
		must(err)
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(body))
		must(err)
		req.Header.Set("Authorization", "Bearer "+workerToken)
		res, err := ts.Client().Do(req)
		must(err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		must(err)
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", path, res.StatusCode, data)
		}
		must(json.Unmarshal(data, into))
	}
	header := protocol.Header{ProtocolVersion: protocol.Version}
	accounts := []string{"personal"}
	var registered protocol.RegisterResponse
	post(protocol.PathRegister, &protocol.RegisterRequest{Header: header, Name: "server", Tags: []string{"linux"},
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: accounts}}, Slots: 1}, &registered)

	put := func(repo string, number int, step, role string) {
		t.Helper()
		ref := store.ItemRef{Repo: repo, Number: number}
		must(s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			if role != "" {
				if _, err := s.EnqueueJob(ctx, tx, store.JobSpec{User: "owner", Item: ref, Session: protocol.Session{
					Role: role, Prompt: "p", Ref: "main", Base: "main", Tier: "standard", Harness: "claude",
					ResultSchema: protocol.ResultPullRequest,
				}}); err != nil {
					return err
				}
			}
			return s.PutItem(ctx, tx, store.Item{Ref: ref, Owner: "owner", FlowName: "default", FlowVersion: flow.Default{}.Version(),
				Step: step, State: json.RawMessage(`{}`)})
		}))
	}
	put("GravionLabs/partition", 2, "implement", "implement")
	var pulled protocol.PullResponse
	post(protocol.PathPull, &protocol.PullRequest{Header: header, FreeSlots: 1,
		Accounts: []protocol.Account{{Harness: "claude", Account: "personal"}}}, &pulled)
	if pulled.Job == nil {
		t.Fatal("no job")
	}
	put("GravionLabs/partition", 1, "handover", "")
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceDispatcher, Key: "handover-1", Type: events.TrackerWrite,
		Item:    &store.ItemRef{Repo: "GravionLabs/partition", Number: 1},
		Payload: json.RawMessage(`{"action":{"kind":"handover","reason":"the checks failed"}}`),
	})
	must(err)
	put("GravionLabs/partition", 3, "review", "review")
	put("GravionLabs/partition", 4, "merged", "")
	put("GravionLabs/other", 9, "checks", "")
	_, _, err = s.AppendEvent(ctx, store.NewEvent{
		Source: store.SourceGitHub, Key: "accepted-3", Type: store.EventItemAccepted,
		Item: &store.ItemRef{Repo: "GravionLabs/partition", Number: 3}, Payload: json.RawMessage(`{"title":"Review me"}`),
	})
	must(err)

	readToken, err := s.CreateReadToken(ctx, "owner", false)
	must(err)
	file := tokenFileWith(t, readToken)
	status := func(more ...string) string {
		t.Helper()
		code, stdout, stderr := runStatus(t, ts.URL, file, pin, more...)
		if code != 0 || stderr != "" {
			t.Fatalf("status %v: %d %q", more, code, stderr)
		}
		if strings.Contains(stdout, readToken) || strings.Contains(stdout, workerToken) {
			t.Fatalf("a token is in the output:\n%s", stdout)
		}
		return stdout
	}

	all := status()
	inOrder(t, all,
		"Handed over (1)", "GravionLabs/partition#1", "the checks failed",
		"Running (1)", "GravionLabs/partition#2", "implement", "owner/server", "since ",
		"Waiting (2)", "GravionLabs/other#9", "checks", "GravionLabs/partition#3", "review session waits", "no_free_slot", "Review me",
		"Workers (1)", "owner/server", "tags linux", "slots 1 used, 0 free", "last heartbeat",
		"Merged items: 1")
	if strings.Contains(all, "SILENT") {
		t.Errorf("a fresh worker is silent:\n%s", all)
	}
	if one := status("--repo", "gravionlabs/OTHER"); strings.Contains(one, "partition#") ||
		!strings.Contains(one, "GravionLabs/other#9") || !strings.Contains(one, "Merged items: 0") {
		t.Errorf("one repository:\n%s", one)
	}
	for _, tt := range []struct {
		args  []string
		items int
	}{{[]string{"--json"}, 5}, {[]string{"--json", "--repo", "GravionLabs/other"}, 1}} {
		out := status(tt.args...)
		must(protocol.ValidateReadState([]byte(out)))
		var state protocol.ReadState
		must(json.Unmarshal([]byte(out), &state))
		if len(state.Items) != tt.items || len(state.Workers) != 1 {
			t.Errorf("%v: %s", tt.args, out)
		}
	}

	post(protocol.PathRegister, &protocol.RegisterRequest{Header: header, Name: "server", Tags: []string{"linux"},
		Harnesses: []protocol.Harness{{Harness: "claude", Accounts: accounts}}, Slots: 1,
		KeptWorktrees: new(1), KeptBytes: new(int64(1)),
		Kept: []protocol.KeptLease{{Job: pulled.Job.JobID, Lease: pulled.Job.LeaseID}}}, &registered)
	inOrder(t, status("--kept"), "Kept worktrees (1)", "owner/server", pulled.Job.JobID+"-"+pulled.Job.LeaseID, "GravionLabs/partition#2")

	// A worker token is not a read token.
	code, _, stderr := runStatus(t, ts.URL, tokenFileWith(t, workerToken), pin)
	if code != 1 || !strings.Contains(stderr, "refused the token") || strings.Contains(stderr, workerToken) {
		t.Errorf("worker token: %d %q", code, stderr)
	}
}

func TestPrintStatusNamesBlockedIssuesAndUnreadRepositories(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	state := protocol.ReadState{
		ReadAt: now,
		BlockedIssues: []protocol.ReadBlockedIssue{
			{Repo: "o/r", Number: 6, Title: "Wait\x1b[2J here", Blockers: []string{"o/r#3", "o/lib#2"}, ReadAt: now.Add(-time.Minute)},
			{Repo: "o/other", Number: 1, Title: "Elsewhere", Blockers: []string{"o/other#2"}, ReadAt: now},
		},
		UnreadRepos: []string{"o/new"},
	}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "Waiting for a blocker (2)", "o/r#6", "waits for #3, o/lib#2", "(1m0s ago)",
		"Wait[2J here", "o/other#1", "Blockers unknown, repository not read yet (1)", "o/new")

	one := onlyRepo(state, "O/R")
	if len(one.BlockedIssues) != 1 || one.BlockedIssues[0].Number != 6 || len(one.UnreadRepos) != 0 {
		t.Errorf("only o/r: %+v, unread %v", one.BlockedIssues, one.UnreadRepos)
	}

	// An older dispatcher sends neither.
	out.Reset()
	if err := printStatus(&out, protocol.ReadState{ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "blocker") || strings.Contains(out.String(), "not read yet") {
		t.Errorf("status:\n%s", out.String())
	}
}

func TestPrintStatusNamesTheIssuesWhoseBreakdownLabelStartsNothing(t *testing.T) {
	t.Parallel()
	state := protocol.ReadState{RefusedBreakdowns: []protocol.ReadRefusedBreakdown{
		{Repo: "o/r", Number: 6, Reason: "the issue is not a Feature"}, {Repo: "o/other", Number: 1, Reason: "x"},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "Breakdown label starts nothing (2)", "o/r#6", "the issue is not a Feature", "o/other#1")
	if one := onlyRepo(state, "O/R"); len(one.RefusedBreakdowns) != 1 || one.RefusedBreakdowns[0].Number != 6 {
		t.Errorf("only o/r: %+v", one.RefusedBreakdowns)
	}
	out.Reset()
	if err := printStatus(&out, protocol.ReadState{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Breakdown label") {
		t.Errorf("status:\n%s", out.String())
	}
}

func TestPrintStatusNamesOpenReleases(t *testing.T) {
	t.Parallel()
	state := protocol.ReadState{Releases: []protocol.ReadRelease{
		{Repo: "o/r", Number: 2, Step: "testing", Open: true, Waiting: "a person\x1b[31m", NeedsPerson: true},
		{Repo: "o/r", Number: 1, Step: "stopped", Reason: "a person stopped it"},
		{Repo: "o/s", Number: 3, Step: "building", Open: true, Waiting: "the run"},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{"Releases (2)", "o/r#release-2 testing WAITS FOR A PERSON: a person[31m", "o/s#release-3 building waits for the run"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}
	if strings.Contains(text, "release-1") {
		t.Errorf("an ended release is named:\n%s", out.String())
	}
	if got := onlyRepo(state, "O/S").Releases; len(got) != 1 || got[0].Number != 3 {
		t.Errorf("of one repository: %+v", got)
	}
}

func TestStatusListsAReleasedHandoverWithTheBlockedIssuesOnly(t *testing.T) {
	t.Parallel()
	state := protocol.ReadState{
		Items: []protocol.ReadItem{
			{Repo: "o/r", Number: 6, Step: "handover", HandoverReason: "taken back",
				WaitsForBlockers: []string{"o/r#796", "o/lib#2"}},
			{Repo: "o/r", Number: 8, Step: "handover", HandoverReason: "checks are red"},
		},
		BlockedIssues: []protocol.ReadBlockedIssue{{Repo: "o/r", Number: 6, Blockers: []string{"o/r#796", "o/lib#2"}}},
	}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "Handed over (1)", "o/r#8", "Waiting (0)", "Waiting for a blocker (1)", "o/r#6", "waits for #796, o/lib#2")
	if strings.Contains(out.String(), "taken back") {
		t.Errorf("the old reason is shown:\n%s", out.String())
	}
}

func TestStatusShowsTheLastBackup(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	at := now.Add(-2 * time.Hour)
	for name, tc := range map[string]struct {
		backup *protocol.ReadBackup
		want   string
	}{
		"none":    {&protocol.ReadBackup{}, "Last backup: none recorded\n\n"},
		"a good":  {&protocol.ReadBackup{At: &at}, "Last backup: 2030-01-02 08:00Z (2h0m0s ago)\n\n"},
		"too old": {&protocol.ReadBackup{At: &at, TooOld: true}, "Last backup: 2030-01-02 08:00Z (2h0m0s ago)  WARNING: older than warn_after of settings backup\n\n"},
		// A dispatcher of an older release.
		"nothing said": {nil, ""},
	} {
		var out bytes.Buffer
		if err := printStatus(&out, protocol.ReadState{ReadAt: now, Backup: tc.backup}); err != nil {
			t.Fatal(err)
		}
		if tc.want == "" && strings.Contains(out.String(), "backup") || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%s:\n%s", name, out.String())
		}
	}
}

func TestStatusWordsTheReasonsOfARight(t *testing.T) {
	t.Parallel()
	for reason, want := range map[string]string{
		protocol.WaitUserDisabled:   "its user is switched off (user_disabled)",
		protocol.WaitOpenItemsLimit: "its repository has as many items in work as its limit (open_items_limit)",
		protocol.WaitNotGranted:     "the repository is not granted to its user (not_granted)",
		protocol.WaitNoFreeSlot:     "no_free_slot",
	} {
		if got := waitText(reason, ""); got != want {
			t.Errorf("%s: %q, want %q", reason, got, want)
		}
	}
	want := "its repository has twice as many items in work as its limit, with those that wait for their merge (open_items_limit)"
	if got := waitText(protocol.WaitOpenItemsLimit, protocol.OpenItemsAll); got != want {
		t.Errorf("at twice the limit: %q, want %q", got, want)
	}
}

func TestPrintStatusNamesTheRepositoriesThatCannotBeRead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	state := protocol.ReadState{ReadAt: now, UnreadableRepos: []protocol.ReadUnreadableRepo{
		{Repo: "o/r", Code: protocol.UnreadableBaseBranchMissing, Reason: "the base branch does not exist",
			Branch: "release/next\x1b[2J", Since: now.Add(-time.Minute)},
		{Repo: "o/other", Code: protocol.UnreadableReadFailed, Reason: "the last read failed", Since: now},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(), "Repositories that cannot be read (2)", "o/r", "base_branch_missing", "(1m0s ago)",
		"the base branch does not exist: release/next[2J", "o/other", "read_failed", "the last read failed")

	if got := onlyRepo(state, "O/R").UnreadableRepos; len(got) != 1 || got[0].Repo != "o/r" {
		t.Errorf("only o/r: %+v", got)
	}

	out.Reset()
	if err := printStatus(&out, protocol.ReadState{ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "cannot be read") {
		t.Errorf("status:\n%s", out.String())
	}
}

func TestPrintKeptWorktrees(t *testing.T) {
	t.Parallel()
	state := protocol.ReadState{Workers: []protocol.ReadWorker{
		{User: "owner", Name: "server", KeptWorktrees: new(5), Kept: []protocol.ReadKept{
			{Job: "job-1", Lease: "lease-2", Repo: "o/r", Number: 3, Title: "Done\x1b[2J", Ended: protocol.EndedMerged},
			{Job: "job-4", Lease: "lease-5", Repo: "o/other", Number: 6, Ended: protocol.EndedClosed},
			{Job: "job-7", Lease: "lease-8", Repo: "o/r", Number: 9},
			{Job: "job-10", Lease: "lease-11", Repo: "o/r", Number: 1, Kind: "task"},
			{Job: "job-12", Lease: "lease-13"},
		}},
		{User: "owner", Name: "old", KeptWorktrees: new(2)},
		{User: "owner", Name: "empty", KeptWorktrees: new(0)},
	}}
	print := func(repo string) string {
		t.Helper()
		var out bytes.Buffer
		if err := printKeptWorktrees(&out, state, repo); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	all := print("")
	inOrder(t, all, "Kept worktrees (5)",
		"owner/server", "job-1-lease-2", "o/r#3", "safe to remove: merged", "Done[2J",
		"job-4-lease-5", "o/other#6", "safe to remove: issue closed",
		"job-7-lease-8", "o/r#9", "job-10-lease-11", "o/r#task-1", "job-12-lease-13", "item unknown",
		"owner/old: 2 more, not named")
	if strings.Count(all, "safe to remove") != 2 || strings.Contains(all, "empty") || strings.Contains(all, "\x1b") {
		t.Errorf("output:\n%s", all)
	}
	one := print("O/Other")
	if !strings.Contains(one, "Kept worktrees (1)") || !strings.Contains(one, "o/other#6") || strings.Contains(one, "o/r#") ||
		strings.Contains(one, "not named") {
		t.Errorf("one repository:\n%s", one)
	}
	if got := onlyRepo(state, "o/other").Workers[0].Kept; len(got) != 1 || got[0].Number != 6 {
		t.Errorf("kept worktrees of one repository: %+v", got)
	}
}

func TestPrintStatusSaysSinceWhenTheInstanceIsIdle(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 26, 4, 0, 0, 0, time.UTC)
	state := protocol.ReadState{ReadAt: now, Idle: &protocol.ReadIdle{Since: now.Add(-time.Hour), Holders: []protocol.ReadIdleHolder{
		{Repo: "o/r", Number: 7, Reason: protocol.HolderNotReleased, Holds: 3, Title: "Pay\x1b[2J by card"},
		{Repo: "o/r", Number: 1, Reason: protocol.HolderHandedOver, Holds: 1},
		{Repo: "o/other", Number: 8, Reason: protocol.HolderMergedOpen},
	}}}
	var out bytes.Buffer
	if err := printStatus(&out, state); err != nil {
		t.Fatal(err)
	}
	inOrder(t, out.String(),
		"Idle since 2026-12-26 03:00Z (1h0m0s ago)", "Holding up (3)",
		"o/r#7", "not released", "holds up 3", "Pay[2J by card",
		"o/r#1", "handed over", "holds up 1", "o/other#8", "merged but still open", "holds up 0")

	out.Reset()
	if err := printStatus(&out, onlyRepo(state, "o/r")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "o/other") || !strings.Contains(out.String(), "o/r#7") {
		t.Errorf("one repository:\n%s", out.String())
	}

	out.Reset()
	if err := printStatus(&out, protocol.ReadState{ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Idle") {
		t.Errorf("not idle:\n%s", out.String())
	}
}

func TestPrintStatusNamesTheMergeTrains(t *testing.T) {
	t.Parallel()
	state := protocol.ReadState{Trains: []protocol.ReadTrain{
		{Repo: "o/r", Base: "main", Number: 3, State: protocol.TrainTesting, Pulls: []int{12, 13}},
		{Repo: "o/r", Base: "main", State: protocol.TrainWaiting, Pulls: []int{14}},
		{Repo: "o/other", Base: "main", Number: 1, State: protocol.TrainBuilding, Pulls: []int{15}},
	}}
	var out bytes.Buffer
	if err := printStatus(&out, onlyRepo(state, "o/r")); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(strings.Fields(out.String()), " ")
	if !strings.Contains(got, "Trains (2) o/r main train 3 testing #12, #13 o/r main next train waiting #14") {
		t.Errorf("status:\n%s", out.String())
	}
	out.Reset()
	if err := printStatus(&out, protocol.ReadState{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Trains") {
		t.Errorf("status without a train:\n%s", out.String())
	}
}

func TestStatusCountsAHandoverOfAReplayRunApart(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	item := protocol.ReadItem{Repo: "o/r", Number: 7, Step: flow.StepHandover, Inactive: protocol.InactiveReplay}
	if err := printStatus(&out, protocol.ReadState{Items: []protocol.ReadItem{item}}); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "Handed over in replay runs: 1") || strings.Contains(got, "o/r#7") ||
		strings.Contains(got, "Closed or taken back") {
		t.Errorf("status:\n%s", got)
	}
}
