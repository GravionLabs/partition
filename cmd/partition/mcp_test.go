package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
)

// runMCP sends the lines to partition mcp and returns its exit code, stdout and
// stderr.
func runMCP(url, tokenFile, fingerprint string, lines ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := mcpCommand([]string{"--dispatcher", url, "--token-file", tokenFile, "--fingerprint", fingerprint},
		strings.NewReader(strings.Join(lines, "\n")+"\n"), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func toolCall(id int, name, arguments string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, name, arguments)
}

// toolTexts reads stdout, which holds messages of the protocol only, and
// returns the text of each tool result.
func toolTexts(t *testing.T, stdout string) []string {
	t.Helper()
	var texts []string
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		var message struct {
			JSONRPC string `json:"jsonrpc"`
			Result  struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &message); err != nil || message.JSONRPC != "2.0" || len(message.Result.Content) != 1 {
			t.Fatalf("not a tool result: %q", line)
		}
		texts = append(texts, message.Result.Content[0].Text)
	}
	return texts
}

func TestMCPChecksItsArguments(t *testing.T) {
	t.Parallel()
	file := tokenFileWith(t, secretToken)
	good := "sha256:" + strings.Repeat("0", 64)
	for name, tt := range map[string]struct {
		url, file, pin string
		code           int
		want           string
	}{
		"nothing":                 {"", file, good, 2, "usage: partition mcp"},
		"fingerprint":             {"https://x", file, secretToken, 2, "--fingerprint must be"},
		"token as the token file": {"https://x", secretToken, good, 1, "token file: stat: "},
		"no token file":           {"https://x", filepath.Join(t.TempDir(), "none"), good, 1, "token file: "},
		"no https":                {"http://x", file, good, 1, "not an https URL"},
	} {
		code, stdout, stderr := runMCP(tt.url, tt.file, tt.pin)
		if code != tt.code || stdout != "" || !strings.Contains(stderr, tt.want) || strings.Contains(stderr, "SECRET") {
			t.Errorf("%s: %d %q %q", name, code, stdout, stderr)
		}
	}
}

// The options of the tools that wrote are refused before anything is asked, and
// so are the commands of their sign-in.
func TestTheSignInOfTheCommandLineIsGone(t *testing.T) {
	t.Parallel()
	file := tokenFileWith(t, secretToken)
	for _, args := range [][]string{
		{"mcp", "--write", "--dispatcher", "https://x", "--token-file", file, "--fingerprint", "sha256:" + strings.Repeat("0", 64)},
		{"mcp", "--login-file", file, "--dispatcher", "https://x", "--token-file", file, "--fingerprint", "sha256:" + strings.Repeat("0", 64)},
		{"login", "--web", "https://x"},
		{"logout"},
	} {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		refused := strings.Contains(stderr.String(), "not defined: -") || strings.Contains(stderr.String(), "unknown command")
		if code != 2 || stdout.Len() != 0 || !refused {
			t.Errorf("%v: %d %q %q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestMCPAgainstTheDispatcher(t *testing.T) {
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

	for number, owner := range []string{"owner", "other"} {
		must(s.CreateUser(ctx, owner))
		ref := store.ItemRef{Repo: "GravionLabs/" + owner, Number: number + 1}
		must(s.GrantRepo(ctx, owner, ref.Repo))
		must(s.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
			return s.PutItem(ctx, tx, store.Item{Ref: ref, Owner: owner, FlowName: "default", FlowVersion: 1,
				Step: "checks", State: json.RawMessage(`{}`)})
		}))
		_, err := s.CreateToken(ctx, owner, owner+"-machine")
		must(err)
		_, _, err = s.AppendEvent(ctx, store.NewEvent{
			Source: store.SourceGitHub, Key: "accepted-" + owner, Type: store.EventItemAccepted,
			Item: &ref, Payload: json.RawMessage(`{"title":"Title of ` + owner + `"}`),
		})
		must(err)
	}

	readToken, err := s.CreateReadToken(ctx, "owner", false)
	must(err)
	file := tokenFileWith(t, readToken)
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	calls := []string{
		toolCall(1, "state", "{}"),
		toolCall(2, "workers", "{}"),
		toolCall(3, "item", `{"repo":"GravionLabs/owner","number":1}`),
		toolCall(4, "figures", `{"since":"`+since+`"}`),
		toolCall(5, "item", `{"repo":"GravionLabs/other","number":2}`),
	}
	code, stdout, stderr := runMCP(ts.URL, file, pin, calls...)
	if code != 0 || stderr != "" || strings.Contains(stdout, readToken) {
		t.Fatalf("%d %q %q", code, stderr, stdout)
	}
	texts := toolTexts(t, stdout)
	for i, want := range []string{"Title of owner", "owner-machine", "item.accepted", `"merged":0`, "there is no item GravionLabs/other#2"} {
		if !strings.Contains(texts[i], want) {
			t.Errorf("call %d: %q is missing in %s", i+1, want, texts[i])
		}
	}
	// Nothing of the other user.
	for i, text := range texts[:4] {
		if strings.Contains(text, "other") {
			t.Errorf("call %d shows another user: %s", i+1, text)
		}
	}

	must(s.RevokeReadToken(ctx, "owner"))
	code, stdout, stderr = runMCP(ts.URL, file, pin, calls[0], calls[1])
	if code != 0 || stderr != "" || strings.Contains(stdout, readToken) {
		t.Fatalf("revoked: %d %q %q", code, stderr, stdout)
	}
	for _, text := range toolTexts(t, stdout) {
		if !strings.Contains(text, "refused the token") {
			t.Errorf("revoked: %s", text)
		}
	}
}
