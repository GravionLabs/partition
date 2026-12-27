package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

func TestUserCreateGrantAndLinkNameWhoAsks(t *testing.T) {
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	t.Setenv(envDatabaseURL, url)
	cmd := func(wantCode int, args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
	}
	cmd(0, "user", "create", "boss")
	cmd(0, "user", "create", "--by", "boss", "alice")
	cmd(0, "user", "grant", "alice", "acme/shop", "--by=boss")
	cmd(0, "user", "link", "alice", "account-1", "--by", "boss")
	// A sub of an identity provider may start with a dash.
	cmd(0, "user", "link", "alice", "-account-2")
	cmd(0, "user", "link", "alice", "-account-3", "--by", "boss")
	cmd(0, "user", "link", "--by=boss", "alice", "--account-4")
	cmd(1, "user", "create", "carol", "--by", "nobody")
	// An empty variable of a script is not the option left out.
	cmd(2, "user", "create", "carol", "--by", "")
	cmd(2, "user", "create", "carol", "--by=")
	cmd(2, "user", "grant", "alice", "acme/site", "--by")
	cmd(2, "user", "unlink", "alice", "account-1", "--by", "boss")

	pool, err := store.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var got string
	if err := pool.QueryRow(context.Background(), `
		SELECT string_agg(type || ' ' || (payload->>'user') || ' ' || coalesce(payload->>'by', '-') || ' ' || (payload->>'via'),
			', ' ORDER BY position) FROM events`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := "user.created boss - server, user.created alice boss server, " +
		"user.granted alice boss server, user.account_linked alice boss server, " +
		"user.account_linked alice - server, user.account_linked alice boss server, user.account_linked alice boss server"
	if got != want {
		t.Errorf("events %q, want %q", got, want)
	}
}

func TestStoreCommandsCheckTheirArguments(t *testing.T) {
	t.Setenv(envDatabaseURL, "")
	tests := []struct {
		args       []string
		wantCode   int
		wantStderr string
	}{
		{[]string{"db"}, 2, "db needs a subcommand"},
		{[]string{"user", "delete", "x"}, 2, `unknown command "user delete"`},
		{[]string{"user", "create"}, 2, "usage: partition user create <name>"},
		{[]string{"user", "grant", "owner"}, 2, "usage: partition user grant <name> <owner/repo>"},
		{[]string{"user", "link", "owner"}, 2, "usage: partition user link <user> <account>"},
		{[]string{"user", "unlink", "owner"}, 2, "usage: partition user unlink <user> <account>"},
		{[]string{"user", "revoke", "owner", "--by", "owner"}, 2, "usage: partition user revoke <user> <owner/repo> --by <user>"},
		{[]string{"user", "disable", "owner"}, 2, "usage: partition user disable <user> --by <user>"},
		{[]string{"user", "enable", "--by", "owner"}, 2, "usage: partition user enable <user> --by <user>"},
		{[]string{"user", "link-github", "owner", "--by", "owner"}, 2, "usage: partition user link-github <user> <login> --by <user>"},
		{[]string{"user", "unlink-github", "owner", "octocat"}, 2, "usage: partition user unlink-github <user> <login> --by <user>"},
		{[]string{"user", "disable", "owner", "--by", "owner"}, 1, "PARTITION_DATABASE_URL is not set"},
		{[]string{"token", "create", "owner"}, 2, "usage: partition token create <user> <worker>"},
		{[]string{"token", "revoke", "a", "b", "c"}, 2, "usage: partition token revoke <user> <worker>"},
		{[]string{"token", "create-read", "--all"}, 2, "usage: partition token create-read"},
		{[]string{"token", "revoke-read"}, 2, "usage: partition token revoke-read"},
		{[]string{"report"}, 2, "usage: partition report --since"},
		{[]string{"report", "--since", "2026-12-22", "--format", "csv"}, 2, "usage: partition report --since"},
		{[]string{"report", "--since", "2026-12-22", "--by", "tier"}, 2, "usage: partition report --since"},
		{[]string{"report", "--since", "yesterday"}, 2, "is not a time"},
		{[]string{"report", "--since", "2026-12-22", "--compare-until", "2026-12-21"}, 2, "usage: partition report --since"},
		{[]string{"report", "--since", "2026-12-22", "--compare", "before"}, 2, "is not a time"},
		{[]string{"report", "--since", "2026-12-22"}, 1, "PARTITION_DATABASE_URL is not set"},
		{[]string{"item", "resume", "owner"}, 2, "usage: partition item resume <user> <owner/repo#n>"},
		{[]string{"item", "take", "owner"}, 2, "usage: partition item take <user> <owner/repo#n>"},
		{[]string{"item", "show"}, 2, "usage: partition item show <owner/repo#n>"},
		{[]string{"user", "create", "owner"}, 1, "PARTITION_DATABASE_URL is not set"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestStoreCommands(t *testing.T) {
	url := storetest.NewDatabase(t)
	t.Setenv(envDatabaseURL, url)
	cmd := func(wantCode int, args ...string) (string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode {
			t.Fatalf("partition %s = %d, want %d; stderr %q", strings.Join(args, " "), code, wantCode, stderr.String())
		}
		return stdout.String(), stderr.String()
	}

	if out, _ := cmd(0, "db", "migrate"); out != "Applied migration 1.\nApplied migration 2.\nApplied migration 3.\nApplied migration 4.\nApplied migration 5.\nApplied migration 6.\nApplied migration 7.\nApplied migration 8.\nApplied migration 9.\nApplied migration 10.\nApplied migration 11.\nApplied migration 12.\nApplied migration 13.\nApplied migration 14.\nApplied migration 15.\nApplied migration 16.\nApplied migration 17.\nApplied migration 18.\nApplied migration 19.\nApplied migration 20.\nApplied migration 21.\nApplied migration 22.\nApplied migration 23.\nApplied migration 24.\nApplied migration 25.\nApplied migration 26.\n" {
		t.Errorf("first migrate printed %q", out)
	}
	if out, _ := cmd(0, "db", "migrate"); out != "The database is up to date.\n" {
		t.Errorf("second migrate printed %q", out)
	}
	cmd(0, "user", "create", "owner")
	if _, errOut := cmd(1, "user", "create", "owner"); !strings.Contains(errOut, "already exists") {
		t.Errorf("duplicate user: stderr %q", errOut)
	}
	cmd(0, "user", "grant", "owner", "GravionLabs/partition")
	if _, errOut := cmd(1, "user", "grant", "nobody", "GravionLabs/partition"); !strings.Contains(errOut, "not found") {
		t.Errorf("grant to an unknown user: stderr %q", errOut)
	}

	cmd(0, "user", "create", "other")
	if out, _ := cmd(0, "user", "link", "owner", "account-1"); !strings.Contains(out, "Linked account account-1 to user owner") {
		t.Errorf("link printed %q", out)
	}
	cmd(0, "user", "link", "owner", "account-2")
	if _, errOut := cmd(1, "user", "link", "other", "account-1"); !strings.Contains(errOut, `linked to user "owner"`) {
		t.Errorf("a second user for an account: stderr %q", errOut)
	}
	if _, errOut := cmd(1, "user", "link", "nobody", "account-3"); !strings.Contains(errOut, "not found") {
		t.Errorf("a link to an unknown user: stderr %q", errOut)
	}
	cmd(0, "user", "unlink", "owner", "account-1")
	cmd(1, "user", "unlink", "owner", "account-1")
	cmd(0, "user", "link", "other", "account-1")

	for item, want := range map[string]string{
		"GravionLabs/partition": "is not an item", "GravionLabs/partition#0": "is not an item",
		"GravionLabs/partition#7": "not found", "GravionLabs/other#7": "is not granted",
		"GravionLabs/partition#task-7": "is a task",
	} {
		if _, errOut := cmd(1, "item", "resume", "owner", item); !strings.Contains(errOut, want) {
			t.Errorf("item resume %s: stderr %q, want %q", item, errOut, want)
		}
	}

	for item, want := range map[string]string{
		"GravionLabs/partition#7": "not found", "GravionLabs/other#7": "is not granted",
		"GravionLabs/partition#task-7": "is a task",
	} {
		if _, errOut := cmd(1, "item", "take", "owner", item); !strings.Contains(errOut, want) {
			t.Errorf("item take %s: stderr %q, want %q", item, errOut, want)
		}
	}
	// An item in work is taken over.
	pool2, err := store.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool2.Close()
	if _, err := pool2.Exec(context.Background(), `INSERT INTO items (repo, number, flow_name, flow_version, step)
		VALUES ('GravionLabs/partition', 8, 'default', 7, 'implement')`); err != nil {
		t.Fatal(err)
	}
	if out, _ := cmd(0, "item", "take", "owner", "GravionLabs/partition#8"); !strings.Contains(out, "Took GravionLabs/partition#8 over for user owner") ||
		!strings.Contains(out, "up to 30 s") || !strings.Contains(out, "had not committed are lost") {
		t.Errorf("item take printed %q", out)
	}

	if out, _ := cmd(0, "item", "show", "GravionLabs/partition#8"); !strings.Contains(out, "of kind default:") ||
		!strings.Contains(out, "The item has no review.") {
		t.Errorf("item show printed %q", out)
	}
	if _, errOut := cmd(1, "item", "show", "GravionLabs/partition#99"); !strings.Contains(errOut, "there is no item") {
		t.Errorf("item show of no item: stderr %q", errOut)
	}

	if out, _ := cmd(0, "report", "--since", "2026-12-22"); !strings.Contains(out, "| Merged by partition | 0 |") {
		t.Errorf("report printed %q", out)
	}
	if out, _ := cmd(0, "report", "--since", "2026-12-22", "--until", "2026-12-22T08:00", "--format", "json"); !json.Valid([]byte(out)) || !strings.Contains(out, `"until": "2026-12-22T08:00:00Z"`) {
		t.Errorf("report as JSON printed %q", out)
	}
	for _, listed := range []bool{false, true} {
		var option []string
		if listed {
			option = []string{"--findings"}
		}
		markdown := append([]string{"report", "--since", "2026-12-22"}, option...)
		if out, _ := cmd(0, markdown...); strings.Contains(out, "### Findings") != listed {
			t.Errorf("partition %s printed %q", strings.Join(markdown, " "), out)
		}
		var one struct {
			Findings map[string]json.RawMessage `json:"findings"`
		}
		out, _ := cmd(0, append(markdown, "--format", "json")...)
		if err := json.Unmarshal([]byte(out), &one); err != nil {
			t.Fatal(err)
		}
		if _, ok := one.Findings["list"]; ok != listed {
			t.Errorf("findings.list present = %t, want %t: %s", ok, listed, out)
		}
		// The period of the last hour is known, for the take of item 8.
		now := time.Now().UTC()
		both := append([]string{"report", "--since", now.Add(-time.Hour).Format(time.RFC3339),
			"--compare", now.Add(-3 * time.Hour).Format(time.RFC3339), "--format", "json"}, option...)
		if out, _ := cmd(0, both...); strings.Contains(out, `"finding_list"`) != listed {
			t.Errorf("finding_list present, want %t: %s", listed, out)
		}
	}
	// --by adds the groups, of one period and of both of a comparison.
	for by, title := range map[string]string{"flow": "### By flow version", "model": "### By role and model"} {
		now := time.Now().UTC()
		one := []string{"report", "--since", now.Add(-time.Hour).Format(time.RFC3339), "--by", by}
		both := append(slices.Clone(one), "--compare", now.Add(-3*time.Hour).Format(time.RFC3339))
		for _, args := range [][]string{one, both} {
			if out, _ := cmd(0, args...); !strings.Contains(out, title) {
				t.Errorf("partition %s printed %q", strings.Join(args, " "), out)
			}
		}
		if out, _ := cmd(0, append(one, "--format", "json")...); !strings.Contains(out, `"by": "`+by+`"`) {
			t.Errorf("--by %s as JSON: %s", by, out)
		}
		if out, _ := cmd(0, append(both, "--format", "json")...); !strings.Contains(out, `"group_differences"`) {
			t.Errorf("--by %s compared as JSON: %s", by, out)
		}
	}
	if out, _ := cmd(0, "report", "--since", "2026-12-22", "--format", "json"); !strings.Contains(out, `"items_with_parts": 0`) ||
		!strings.Contains(out, `"session_minutes_per_merged_item": null`) {
		t.Errorf("parts as JSON: %s", out)
	}
	compare := []string{"report", "--since", "2026-12-22", "--until", "2026-12-23", "--repo", "acme/website", "--compare", "2026-12-21"}
	if out, _ := cmd(0, compare...); !strings.Contains(out, "Before: 2026-12-21 00:00 to 2026-12-22 00:00 UTC") ||
		!strings.Contains(out, "| Merged items | unknown | unknown | unknown |") || !strings.Contains(out, "say little") ||
		!strings.Contains(out, "| All roles | unknown | unknown | unknown |") || !strings.Contains(out, "| Handed over to a person | unknown |") {
		t.Errorf("comparison: %s", out)
	}
	if out, _ := cmd(0, append(compare, "--compare-until", "2026-12-21T12:00", "--format", "json")...); !json.Valid([]byte(out)) ||
		!strings.Contains(out, `"until": "2026-12-21T12:00:00Z"`) || !strings.Contains(out, `"merged_items": null`) {
		t.Errorf("comparison as JSON: %s", out)
	}
	if _, errOut := cmd(1, "report", "--since", "2026-12-22", "--until", "2026-12-23", "--compare", "2026-12-21T12:00"); !strings.Contains(errOut, "overlap") {
		t.Errorf("overlapping periods: %s", errOut)
	}
	if _, errOut := cmd(1, "report", "--since", "2026-12-22", "--until", "2026-12-21"); !strings.Contains(errOut, "not after its start") {
		t.Errorf("report of an empty period: stderr %q", errOut)
	}

	out, _ := cmd(0, "token", "create", "owner", "mac")
	token := strings.TrimSuffix(out, "\n")
	if !strings.HasPrefix(token, "ptn_") || strings.Contains(token, "\n") {
		t.Fatalf("token create printed %q, want one token line", out)
	}

	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if id.User != "owner" || id.Worker != "mac" {
		t.Errorf("the token names %+v", id)
	}

	out, errOut := cmd(0, "token", "create-read", "owner", "--all")
	read := strings.TrimSuffix(out, "\n")
	if !strings.HasPrefix(read, "ptr_") || strings.Contains(read, "\n") || strings.Contains(errOut, read) {
		t.Fatalf("token create-read printed %q and %q", out, errOut)
	}
	reader, err := s.AuthenticateReader(ctx, read)
	if err != nil || reader.User != "owner" || !reader.All {
		t.Errorf("the read token names %+v, %v", reader, err)
	}
	var stored int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM read_tokens WHERE token_hash = sha256(convert_to($1, 'UTF8'))`, read).Scan(&stored); err != nil || stored != 1 {
		t.Errorf("stored hashes: %d, %v", stored, err)
	}
	// A new token replaces the older one.
	out, _ = cmd(0, "token", "create-read", "owner")
	if _, err := s.AuthenticateReader(ctx, read); !errors.Is(err, store.ErrUnknownToken) {
		t.Errorf("the replaced token: %v", err)
	}
	cmd(0, "token", "revoke-read", "owner")
	if _, err := s.AuthenticateReader(ctx, strings.TrimSuffix(out, "\n")); !errors.Is(err, store.ErrRevokedToken) {
		t.Errorf("after revoke-read: %v", err)
	}
	cmd(1, "token", "revoke-read", "nobody")
	cmd(1, "token", "create-read", "nobody")

	cmd(0, "token", "revoke", "owner", "mac")
	if _, err := s.Authenticate(ctx, token); !errors.Is(err, store.ErrRevokedToken) {
		t.Errorf("after revoke: %v, want ErrRevokedToken", err)
	}
	cmd(1, "token", "revoke", "owner", "server")
}

func TestTheCommandsOfTheRightsSayWhatTheyChanged(t *testing.T) {
	url := storetest.NewDatabase(t)
	t.Setenv(envDatabaseURL, url)
	cmd := func(wantCode int, want string, args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode || !strings.Contains(stdout.String()+stderr.String(), want) {
			t.Errorf("partition %s = %d %q %q, want %d and %q",
				strings.Join(args, " "), code, stdout.String(), stderr.String(), wantCode, want)
		}
	}
	cmd(0, "Applied", "db", "migrate")
	cmd(0, "Created", "user", "create", "alice")
	cmd(0, "Granted", "user", "grant", "alice", "acme/shop")

	cmd(1, "not found", "user", "revoke", "alice", "acme/site", "--by", "alice")
	cmd(1, "not found", "user", "disable", "nobody", "--by", "alice")
	cmd(1, "not found", "user", "disable", "alice", "--by", "nobody")
	cmd(0, "Revoked the grant of acme/shop from user alice.", "user", "revoke", "alice", "acme/shop", "--by", "alice")
	cmd(0, "nothing changed", "user", "revoke", "alice", "acme/shop", "--by=alice")
	cmd(0, "Switched user alice off.", "user", "disable", "--by", "alice", "alice")
	cmd(0, "switched off already; nothing changed", "user", "disable", "alice", "--by", "alice")
	cmd(0, "Switched user alice on.", "user", "enable", "alice", "--by", "alice")
	cmd(0, "switched on already; nothing changed", "user", "enable", "alice", "--by", "alice")
}

func TestTheCommandsOfTheGitHubLoginsSayWhatTheyChanged(t *testing.T) {
	url := storetest.NewDatabase(t)
	t.Setenv(envDatabaseURL, url)
	cmd := func(wantCode int, want string, args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != wantCode || !strings.Contains(stdout.String()+stderr.String(), want) {
			t.Errorf("partition %s = %d %q %q, want %d and %q",
				strings.Join(args, " "), code, stdout.String(), stderr.String(), wantCode, want)
		}
	}
	cmd(0, "Applied", "db", "migrate")
	cmd(0, "Created", "user", "create", "alice")
	cmd(0, "Created", "user", "create", "bob")

	cmd(0, "Linked GitHub login octocat to user alice.", "user", "link-github", "alice", "OctoCat", "--by", "alice")
	cmd(0, "linked to user alice already; nothing changed", "user", "link-github", "alice", "octocat", "--by", "alice")
	cmd(1, `linked to user "alice"`, "user", "link-github", "bob", "OCTOCAT", "--by", "alice")
	cmd(1, "not found", "user", "link-github", "nobody", "hubot", "--by", "alice")
	cmd(1, "no GitHub login", "user", "link-github", "alice", "octo cat", "--by", "alice")
	cmd(0, "Unlinked GitHub login octocat from user alice.", "user", "unlink-github", "--by", "alice", "alice", "OctoCat")
	cmd(0, "not linked to user alice; nothing changed", "user", "unlink-github", "alice", "octocat", "--by", "alice")
	cmd(1, "not found", "user", "unlink-github", "nobody", "octocat", "--by", "alice")
}
