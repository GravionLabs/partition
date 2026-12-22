package logs

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/logs/logstest"
)

func TestFilterReplacesSecrets(t *testing.T) {
	const known = "value-of-a-known-secret"
	f := NewFilter(known, "short", "")
	for name, tc := range map[string]struct{ text, secret string }{
		"known value":               {"a " + known + " b", known},
		"known, split":              {"a value-of-a-kn\nown-secret b", "own-secret"},
		"known, split and indented": {"a value-of-a-kn\r\n    own-secret b", "own-secret"},
		"GitHub token":              {"x ghp_0123456789abcdefghij y", "0123456789"},
		"GitHub token, split":       {"see\nghp_01234\n56789abcdefghij", "56789abc"},
		"GitHub prefix, split":      {"gh\no_0123456789abcdefghij", "0123456789"},
		"fine-grained token":        {"github_pat_0123456789_abcdefghij", "0123456789"},
		"installation token":        {"ghs_0123456789abcdefghij", "0123456789"},
		"Anthropic key":             {"sk-ant-api03-abcdefghij", "abcdefghij"},
		"Anthropic key, split":      {"sk-ant-api03-abc\ndefghij", "defghij"},
		"partition token":           {"ptn_AAAAbbbbCCCCddddEEEE", "CCCC"},
		"web token, split":          {"eyJhbGciOiJSUzI1NiJ9.eyJpc3Mi\nOiIxIn0.c2lnbmF0dXJl", "c2lnbmF0"},
		"private key":               {"-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA PRIVATE KEY-----", "MIIEow"},
		"private key without end":   {"-----BEGIN OPENSSH PRIVATE KEY-----\nMIIEowIBAAKCAQEA", "MIIEow"},
		"private key without start": {"MIIEowIBAAKCAQEA\n-----END PRIVATE KEY-----", "MIIEow"},
		"header":                    {"Authorization: token abc123def", "abc123def"},
		"header in escaped JSON":    {`{\"Authorization\": \"token abc123def456\"}`, "abc123def456"},
		"header, escaped twice":     {`{\\\"x-api-key\\\":\\\"abc123def456\\\"}`, "abc123def456"},
		"header on two lines":       {"authorization:\n  token abc123def", "abc123def"},
		"bearer on two lines":       {"Bearer\nabc123def456", "abc123def456"},
		"API key header":            {"x-api-key: abc123def", "abc123def"},
		"Basic header, split value": {"Authorization: Basic dXNlcjpwYXNz\nd29yZDEyMzQ1Ng==", "d29yZDEy"},
		"token header, split value": {"Authorization: token abc123\ndef456ghi", "def456"},
		"header, split in three":    {"Authorization: token abc\r\ndef\r\nghi456\" https://a", "ghi456"},
		"bearer, split value":       {"Bearer abc123def456\nghi789jkl", "ghi789"},
		"bearer, split early":       {"Bearer abc\n123def456", "123def456"},
		"API key, split value":      {"x-api-key: abc123\n  def456", "def456"},
		"header name, split":        {"Authoriz\nation: token abcdefgh123", "abcdefgh123"},
		"header name, indented":     {"X-Api\r\n  -Key: abcdefgh123", "abcdefgh123"},
		"header, split at colon":    {"Authorization\n: token abcdefgh123", "abcdefgh123"},
		"header, split scheme":      {"Authorization: tok\nen abcdefgh123", "abcdefgh123"},
		"header, JSON, scheme":      {"{\"Authorization\": \"tok\nen abcdefgh123\"}", "abcdefgh123"},
		"bearer, split scheme":      {"Bea\nrer abcdefgh1234", "abcdefgh1234"},
		"bearer, split twice":       {"Bea\nrer abcd\nefgh1234", "efgh1234"},
		"basic, split scheme":       {"B\r\n\tasic dXNlcjpwYXNz", "dXNlcjpwYXNz"},
		"private key, split space":  {"-----BEGIN RSA PRIVATE\nKEY-----\nMIIabc", "MIIabc"},
		"private key, split word":   {"-----BEGIN OPENSSH PRI\n  VATE KEY-----\nMIIabc", "MIIabc"},
		"private key, split begin":  {"-----BE\nGIN PRIVATE KEY-----\nMIIabc", "MIIabc"},
		"private key, split dashes": {"--\n---BEGIN PRIVATE KEY---\n--\nMIIabc", "MIIabc"},
		"private key, split end":    {"MIIabc\n-----END RSA\nPRIVATE KEY-----", "MIIabc"},
		"URL password":              {"https://user:pa55word@github.com/a/b", "pa55word"},
		"URL password with @":       {"postgres://user:pa@55word@db/x", "55word"},
		"URL password, split":       {"https://user:pa55\nword@github.com/a/b", "word@"},
		"URL token":                 {"https://abcdef123456@github.com", "abcdef123456"},
	} {
		if got := f.Clean(tc.text); strings.Contains(got, tc.secret) || !strings.Contains(got, redacted) {
			t.Errorf("%s: %q", name, got)
		}
	}
	// What follows a value and is no part of it stays.
	for text, kept := range map[string]string{
		"Authorization: token abc123\nHost: example.com":                          "\nHost: example.com",
		"Bearer abc123def456\n\nThe next paragraph":                               "\n\nThe next paragraph",
		"-----BEGIN PRIVATE\nKEY-----\nabc123\n-----E\nND PRIVATE KEY-----\nrest": "\nrest",
		`-H "x-api-key: abc123" \` + "\nhttps://a.example":                        "\nhttps://a.example",
	} {
		if got := f.Clean(text); !strings.HasSuffix(got, kept) || strings.Contains(got, "abc123") {
			t.Errorf("%q became %q", text, got)
		}
	}
	for _, text := range []string{"nothing secret\nhere, a short word", "https://github.com/a/b", "git@github.com:a/b"} {
		if got := f.Clean(text); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
}

func TestFilterComesBeforeCutting(t *testing.T) {
	const known = "value-of-a-known-secret"
	f := NewFilter(known)
	for name, secret := range map[string]string{"known": known, "shape": "ghp_0123456789abcdefghij"} {
		// The cut falls into the middle of the secret.
		got := f.Cut(strings.Repeat("a", 995)+secret+" rest", 1000)
		if strings.Contains(got, secret[:5]) || !strings.HasSuffix(got, " [cut]") {
			t.Errorf("%s: %q", name, got[990:])
		}
	}
	if got := f.Cut(strings.Repeat("ü", 4000), 4000); got != strings.Repeat("ü", 4000) {
		t.Error("a text of exactly the limit was cut")
	}
	if got := f.Cut(strings.Repeat("ü", 4001), 4000); got != strings.Repeat("ü", 4000)+" [cut]" {
		t.Error("a long text was not cut at 4,000 characters")
	}
	// A secret at the end of the window that is looked at.
	long := "-----BEGIN PRIVATE KEY-----\nx\n-----END PRIVATE KEY-----" + strings.Repeat(" ", filterWindow)
	long = long[:filterWindow-10] + known
	if got := f.Cut(long, filterWindow); strings.Contains(got, "value-of") {
		t.Errorf("a part of a secret was sent: %q", got[len(got)-40:])
	}
}

func TestSessionLinesGoToTheViewerOnly(t *testing.T) {
	if _, _, ok := Session(slog.New(slog.DiscardHandler)); ok {
		t.Error("a session without a viewer")
	}
	viewer := logstest.New(t)
	terminal := &buffer{}
	s := shipper(t, viewer.URL(), viewer.Fingerprint(), terminal, 0)
	log, filter, ok := Session(Context(s.Logger(), slog.String("item", "a/b#1")), "token-of-the-worker")
	if !ok {
		t.Fatal("no session")
	}
	if got := filter.Clean(logstest.Key + " token-of-the-worker"); got != redacted+" "+redacted {
		t.Errorf("Clean = %q", got)
	}
	long := strings.Repeat("ü", 4000)
	log.Info("session text", "text", long)
	s.Close()
	viewer.Want("session text", map[string]string{"item": "a/b#1", "service": "worker", "text": long})
	if terminal.String() != "" {
		t.Errorf("the terminal shows %q", terminal.String())
	}
}

// The filter runs in the reader of the harness output, so its time must not
// grow with the square of a text.
func TestFilterWalksRepeatedSchemesOnce(t *testing.T) {
	f := NewFilter()
	for _, line := range []string{"Bearer\n", "Basic \n", "authorization=\n", "x-api-key=a\n", "Bearer a\n"} {
		text := strings.Repeat(line, filterWindow/len(line)+1)
		start := time.Now()
		f.Cut(text, 1000)
		// It takes far below a second; walking again from every match took 36.
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%q repeated took %s", line, took)
		}
	}
	// A match that starts within the value before it has its own token.
	for _, text := range []string{"Bearer abcdefgh\nBearer SECRET-VALUE", "Bearer\nBearer\nBearer SECRET-VALUE", "Authorization: a\nx-api-key= SECRET-VALUE"} {
		if got := f.Clean(text); strings.Contains(got, "SECRET") {
			t.Errorf("Clean(%q) = %q", text, got)
		}
	}
}
