package deploy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// signalIssue is an issue as the stand-in of GitHub holds it.
type signalIssue struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	State     string `json:"state"`
	Reason    string `json:"state_reason,omitempty"`
	CreatedAt string `json:"created_at"`
	User      struct {
		Login string `json:"login"`
	} `json:"user"`
}

// signalsRepo stands for the repository of a product on GitHub.
type signalsRepo struct {
	mu      sync.Mutex
	private bool
	issues  []signalIssue
	// writes are the bodies of the POST requests, as they were sent.
	writes []string
}

func (r *signalsRepo) add(body, state, reason, author string, age time.Duration) {
	issue := signalIssue{Number: len(r.issues) + 1, Body: body, State: state, Reason: reason,
		CreatedAt: time.Now().Add(-age).UTC().Format(time.RFC3339)}
	issue.User.Login = author
	r.issues = append(r.issues, issue)
}

func (r *signalsRepo) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch {
	case req.Method == http.MethodGet && req.URL.Path == "/repos/o/product":
		answer(map[string]bool{"private": r.private})
	case req.Method == http.MethodGet && req.URL.Path == "/repos/o/product/issues":
		page, _ := strconv.Atoi(req.URL.Query().Get("page"))
		size, _ := strconv.Atoi(req.URL.Query().Get("per_page"))
		if req.URL.Query().Get("state") != "all" || page < 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		from := min((page-1)*size, len(r.issues))
		answer(append([]signalIssue{}, r.issues[from:min(from+size, len(r.issues))]...))
	case req.Method == http.MethodPost && req.URL.Path == "/repos/o/product/issues":
		raw, _ := io.ReadAll(req.Body)
		r.writes = append(r.writes, string(raw))
		var sent signalIssue
		_ = json.Unmarshal(raw, &sent)
		r.add(sent.Body, "open", "", "github-actions[bot]", 0)
		w.WriteHeader(http.StatusCreated)
		answer(r.issues[len(r.issues)-1])
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// run runs the script on the report and returns what it printed.
func (r *signalsRepo) run(t *testing.T, report string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	server := httptest.NewServer(r)
	defer server.Close()
	file := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(file, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "signals/signals.mjs", file)
	cmd.Env = append(os.Environ(), "GITHUB_API_URL="+server.URL, "GITHUB_REPOSITORY=o/product",
		"GITHUB_TOKEN=test", "SIGNALS_TRACKER_URL=https://errors.example.com/reports")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// write runs the script, which has to succeed, and returns the number of issues
// it wrote.
func (r *signalsRepo) write(t *testing.T, report string) int {
	t.Helper()
	before := len(r.writes)
	if out, err := r.run(t, report); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return len(r.writes) - before
}

type reportError map[string]any

func report(errors ...reportError) string {
	raw, _ := json.Marshal(map[string]any{"errors": errors})
	return string(raw)
}

func signalError(function, version string) reportError {
	return reportError{"type": "TypeError", "version": version, "count": 3,
		"frames": []any{map[string]any{"file": "src/cart/total.ts", "function": function, "line": 42}}}
}

var signalMark = regexp.MustCompile(`^<!-- signal fingerprint=([0-9a-f]{64}) version=\S* -->\n`)

func fingerprintOf(t *testing.T, e reportError) string {
	t.Helper()
	repo := &signalsRepo{}
	if n := repo.write(t, report(e)); n != 1 {
		t.Fatalf("wrote %d issues for %v", n, e)
	}
	found := signalMark.FindStringSubmatch(repo.issues[0].Body)
	if found == nil {
		t.Fatalf("the first line holds no fingerprint:\n%s", repo.issues[0].Body)
	}
	return found[1]
}

func TestSignalsFingerprintIsTheTypeAndThePlaces(t *testing.T) {
	t.Parallel()
	base := signalError("sum", "1.0.0")
	want := fingerprintOf(t, base)
	moved := signalError("sum", "2.0.0")
	moved["count"] = 99
	moved["frames"] = []any{map[string]any{"file": "src/cart/total.ts", "function": "sum", "line": 57}}
	if got := fingerprintOf(t, moved); got != want {
		t.Error("another version, count or line changes the fingerprint")
	}
	otherType := signalError("sum", "1.0.0")
	otherType["type"] = "RangeError"
	otherFile := signalError("sum", "1.0.0")
	otherFile["frames"] = []any{map[string]any{"file": "src/cart/page.ts", "function": "sum", "line": 42}}
	for name, e := range map[string]reportError{"type": otherType, "file": otherFile, "function": signalError("add", "1.0.0")} {
		if fingerprintOf(t, e) == want {
			t.Errorf("another %s has the same fingerprint", name)
		}
	}
}

func TestSignalsOneIssuePerFingerprint(t *testing.T) {
	t.Parallel()
	mark := "<!-- signal fingerprint=" + fingerprintOf(t, signalError("sum", "1.4.0")) + " version=1.4.0 -->\ntext"
	for _, c := range []struct {
		name, state, reason, version string
		want                         int
	}{
		{"open", "open", "", "2.0.0", 0},
		{"reopened", "open", "reopened", "2.0.0", 0},
		{"not planned", "closed", "not_planned", "2.0.0", 0},
		{"duplicate", "closed", "duplicate", "2.0.0", 0},
		{"no reason", "closed", "", "2.0.0", 0},
		{"completed, same version", "closed", "completed", "1.4.0", 0},
		{"completed, older version", "closed", "completed", "1.3.9", 0},
		{"completed, its pre-release", "closed", "completed", "1.4.0-rc.1", 0},
		{"completed, no version", "closed", "completed", "", 0},
		{"completed, later version", "closed", "completed", "1.4.1", 1},
		{"completed, later by number", "closed", "completed", "1.10.0", 1},
	} {
		repo := &signalsRepo{}
		repo.add(mark, c.state, c.reason, "github-actions[bot]", 48*time.Hour)
		if got := repo.write(t, report(signalError("sum", c.version))); got != c.want {
			t.Errorf("%s: wrote %d, want %d", c.name, got, c.want)
		}
	}
	// A declined one holds also beside a completed one.
	repo := &signalsRepo{}
	repo.add(mark, "closed", "completed", "github-actions[bot]", 48*time.Hour)
	repo.add(mark, "closed", "not_planned", "github-actions[bot]", 48*time.Hour)
	if n := repo.write(t, report(signalError("sum", "3.0.0"))); n != 0 {
		t.Errorf("declined: wrote %d", n)
	}
	// A declined one is found also on a later page of the list.
	repo = &signalsRepo{}
	for range 100 {
		repo.add("another issue of the workflow", "closed", "completed", "github-actions[bot]", 48*time.Hour)
	}
	repo.add(mark, "closed", "not_planned", "github-actions[bot]", 48*time.Hour)
	if n := repo.write(t, report(signalError("sum", "3.0.0"))); n != 0 {
		t.Errorf("declined on the second page: wrote %d", n)
	}
	// Anybody can write the mark: only the workflow's issues count.
	repo = &signalsRepo{}
	repo.add(mark, "closed", "not_planned", "stranger", 48*time.Hour)
	if n := repo.write(t, report(signalError("sum", "1.4.0"))); n != 1 {
		t.Errorf("the mark of a stranger: wrote %d", n)
	}
	// The same error twice in a report, and the report again.
	repo = &signalsRepo{}
	twice := report(signalError("sum", "1.0.0"), signalError("sum", "1.1.0"))
	if n := repo.write(t, twice); n != 1 || !strings.Contains(repo.issues[0].Body, "version=1.1.0 ") {
		t.Errorf("twice in one report: wrote %d, %v", n, repo.issues)
	}
	if n := repo.write(t, twice); n != 0 {
		t.Errorf("the report again: wrote %d", n)
	}
}

func TestSignalsLimits(t *testing.T) {
	t.Parallel()
	var errors []reportError
	for i, name := range []string{"a", "b", "c", "d", "e"} {
		e := signalError(name, "1.0.0")
		e["count"] = i
		errors = append(errors, e)
	}
	all := report(errors...)
	repo := &signalsRepo{}
	if n := repo.write(t, all); n != 3 {
		t.Fatalf("one run wrote %d issues, want 3", n)
	}
	if !strings.Contains(repo.issues[0].Body, "function `e`") {
		t.Errorf("the most frequent does not come first:\n%s", repo.issues[0].Body)
	}
	if n := repo.write(t, all); n != 0 {
		t.Errorf("a second run of the day wrote %d issues", n)
	}
	other := "<!-- signal fingerprint=" + strings.Repeat("0", 64) + " version= -->\n"
	for open, want := range map[int]int{8: 2, 10: 0, 12: 0} {
		repo := &signalsRepo{}
		for range open {
			repo.add(other, "open", "", "github-actions[bot]", 48*time.Hour)
		}
		if n := repo.write(t, all); n != want {
			t.Errorf("with %d open: wrote %d, want %d", open, n, want)
		}
	}
}

func TestSignalsWriteTheAllowedFieldsOnly(t *testing.T) {
	t.Parallel()
	// Put together here, so that no scanner takes it for a real one.
	token := "ghp_" + strings.Repeat("a1B2", 9)
	mail, address := "jane.doe@example.org", "203.0.113.7"
	frame := func(file, function string) map[string]any {
		return map[string]any{"file": file, "function": function, "line": 7,
			"variables": map[string]any{"user": "Jane Doe", "token": token}, "source": "greet('Jane Doe')"}
	}
	full := reportError{
		"type": "TypeError", "version": "1.2.3", "count": 5,
		"first_seen": "2026-12-20T08:00:00Z", "last_seen": "2026-12-27T09:30:00+01:00",
		"link":    "https://errors.example.com/reports/8f3a",
		"message": "Jane Doe <" + mail + "> from " + address + " sent " + token,
		"user":    map[string]any{"name": "Jane Doe", "email": mail, "ip": address},
		"request": map[string]any{"url": "https://app.example.com/?email=" + mail, "headers": "Authorization: Bearer " + token},
		"host":    "jane-laptop", "session": "sess-4711",
		"frames": []any{
			frame("src/greet.ts", "greet"),
			frame("/Users/janedoe/app/src/a.ts", "a"),
			frame(`C:\Users\janedoe\app\a.ts`, "b"),
			frame("home/janedoe/app/a.ts", "c"),
			frame("https://app.example.com/a.js?u="+mail, "d"),
			frame("uploads/"+mail, "e"),
			frame("logs/"+address+"/a.ts", "f"),
			frame("tmp/"+token+"/a.ts", "g"),
			frame("sessions/123e4567-e89b-12d3-a456-426614174000/a.ts", "h"),
			frame("src/b.ts", "greet(name=Jane Doe)"),
		},
	}
	repo := &signalsRepo{}
	if n := repo.write(t, report(full)); n != 1 {
		t.Fatalf("wrote %d issues", n)
	}
	sent := repo.writes[0]
	for _, secret := range []string{"Jane", "jane", "example.org", address, token, "Bearer", "sess-4711", "426614174000", "greet(", "app.example.com"} {
		if strings.Contains(sent, secret) {
			t.Errorf("the issue holds %q:\n%s", secret, sent)
		}
	}
	for _, want := range []string{"Type: `TypeError`", "Version: `1.2.3`", "Count: 5", "First seen: 2026-12-20T08:00:00.000Z",
		"Last seen: 2026-12-27T08:30:00.000Z", "Report: https://errors.example.com/reports/8f3a",
		"`src/greet.ts`, line 7, function `greet`", "- `src/b.ts`, line 7\n"} {
		if !strings.Contains(repo.issues[0].Body, want) {
			t.Errorf("the issue lacks %q:\n%s", want, repo.issues[0].Body)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(sent), &fields); err != nil || len(fields) != 2 {
		t.Errorf("sent more than title and body, such as a label: %s", sent)
	}
}

func TestSignalsLeaveOutWhatHasNotTheShapeOfItsField(t *testing.T) {
	t.Parallel()
	bad := signalError("sum", "10.0.0.1")
	bad["count"] = "Jane"
	bad["first_seen"] = "Jane, yesterday"
	// A long name of a class is no key.
	const long = "AbstractAnnotationConfigDispatcherServletInitializerException"
	bad["type"] = long
	for _, link := range []string{"https://errors.example.com/reports/1?user=jane", "https://errors.example.com/other/1",
		"https://jane@errors.example.com/reports/1", "http://errors.example.com/reports/1", "https://jane.example.com/reports/1"} {
		bad["link"] = link
		repo := &signalsRepo{}
		repo.write(t, report(bad))
		for _, not := range []string{"Report:", "Version:", "Count:", "seen:", "ane", "10.0.0.1"} {
			if len(repo.writes) != 1 || strings.Contains(repo.writes[0], not) {
				t.Errorf("%s: %q in %q", link, not, repo.writes)
			}
		}
	}
	named := &signalsRepo{}
	if n := named.write(t, report(bad)); n != 1 || !strings.Contains(named.issues[0].Body, "Type: `"+long+"`") {
		t.Errorf("a long name: wrote %d, %v", n, named.issues)
	}
	repo := &signalsRepo{}
	if n := repo.write(t, report(
		reportError{"type": "Error: no user Jane Doe", "frames": []any{map[string]any{"file": "a.ts"}}},
		reportError{"type": "TypeError", "frames": []any{map[string]any{"file": "/home/jane/a.ts"}}},
		reportError{"type": "TypeError"},
		nil,
	)); n != 0 {
		t.Errorf("wrote %d issues without a usable type or place", n)
	}
}

func TestSignalsKeepASecurityFlawOutOfAPublicRepository(t *testing.T) {
	t.Parallel()
	marked := signalError("sum", "1.0.0")
	marked["security"] = true
	typed := signalError("sum", "1.0.0")
	typed["type"] = "AccessDeniedException"
	placed := signalError("Login.authenticate", "1.0.0")
	said := signalError("sum", "1.0.0")
	said["message"] = "You have an error in your SQL syntax near 'x'"
	cases := map[string]reportError{"marked": marked, "type": typed, "place": placed, "message": said}
	// Each holds one word of signing in, or of the message, and no other.
	for _, typ := range []string{"SignInError", "LoginFailedException", "LogonError", "JwtExpiredError", "SamlError", "SsoError",
		"LoginValidator", "LoginValidationError", "SignInValidator", "SignInItem", "SignInTerms", "GoogleSSO", "UserSso", "CodeSignIn"} {
		e := signalError("sum", "1.0.0")
		e["type"] = typ
		cases[typ] = e
	}
	for _, function := range []string{"LoginForm.submit", "signIn", "log_in", "loginInfo", "sign_on", "signInValidate", "LOGIN"} {
		cases[function] = signalError(function, "1.0.0")
	}
	for _, file := range []string{"src/login/form.ts", "src/sign-in/form.ts", "src/log-in/form.ts"} {
		e := signalError("sum", "1.0.0")
		e["frames"] = []any{map[string]any{"file": file}}
		cases[file] = e
	}
	for _, message := range []string{"AddressSanitizer: heap-buffer-overflow", "invalid password"} {
		e := signalError("sum", "1.0.0")
		e["message"] = message
		cases[message] = e
	}
	for name, e := range cases {
		public := &signalsRepo{}
		out, err := public.run(t, report(e))
		if err != nil || len(public.writes) != 0 {
			t.Errorf("%s: wrote %q into a public repository (%v)", name, public.writes, err)
		}
		if !strings.Contains(out, "may be security flaws: 1;") || strings.Contains(out, "total.ts") || strings.Contains(out, "Denied") {
			t.Errorf("%s: the log says %q", name, out)
		}
		private := &signalsRepo{private: true}
		if n := private.write(t, report(e)); n != 1 {
			t.Errorf("%s: wrote %d into a private repository", name, n)
		}
	}
	for _, function := range []string{"logInfo", "logInput", "logInvalid", "logOnce", "Dialog.logIndex", "assignIn", "designIndex", "processOrder", "PROCESSOR"} {
		public := &signalsRepo{}
		if n := public.write(t, report(signalError(function, "1.0.0"))); n != 1 {
			t.Errorf("%s: wrote %d, it is no sign-in", function, n)
		}
	}
	// One report of the two that says so is enough.
	public := &signalsRepo{}
	if n := public.write(t, report(signalError("sum", "1.0.0"), marked)); n != 0 {
		t.Errorf("marked once: wrote %d", n)
	}
	if n := public.write(t, report(signalError("AuthorList.render", "1.0.0"))); n != 1 {
		t.Errorf("an author is no sign-in: wrote %d", n)
	}
}

func TestSignalsDoNotPrintTheReport(t *testing.T) {
	t.Parallel()
	for _, broken := range []string{"Jane Doe said", `{"Jane": 1}`} {
		repo := &signalsRepo{}
		out, err := repo.run(t, broken)
		if err == nil || strings.Contains(out, "Jane") || len(repo.writes) != 0 {
			t.Errorf("%q: %v, %q", broken, err, out)
		}
	}
}

func TestSignalsWorkflowOnlyWritesIssuesOnceADay(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("signals/signals.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		On          map[string][]map[string]string
		Permissions map[string]string
		Jobs        map[string]struct {
			Permissions any
		}
	}
	if err := yaml.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	if len(workflow.On) != 1 || len(workflow.On["schedule"]) != 1 ||
		!regexp.MustCompile(`^\d+ \d+ \* \* \*$`).MatchString(workflow.On["schedule"][0]["cron"]) {
		t.Errorf("not one run a day: %v", workflow.On)
	}
	if len(workflow.Permissions) != 1 || workflow.Permissions["issues"] != "write" {
		t.Errorf("permissions %v, want only issues: write", workflow.Permissions)
	}
	for name, job := range workflow.Jobs {
		if job.Permissions != nil {
			t.Errorf("job %s has rights of its own", name)
		}
	}
	for _, file := range []string{"signals/signals.yml", "signals/signals.mjs", "signals/rules.mjs"} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, not := range []string{"partition:ready", "partition issue ready", "labels", "/comments", "PATCH"} {
			if strings.Contains(string(text), not) {
				t.Errorf("%s has %q: it releases nothing", file, not)
			}
		}
	}
}

func TestSignalsReadTheExampleOfThePage(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../docs/signals.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(page), "```json\n")
	example, _, closed := strings.Cut(rest, "```")
	if !found || !closed {
		t.Fatal("the page has no example report")
	}
	repo := &signalsRepo{}
	if n := repo.write(t, example); n != 1 {
		t.Fatalf("wrote %d issues for the example", n)
	}
	for _, want := range []string{"Report: https://errors.example.com/reports/8f3a", "function `CartPage.render`", "Count: 12"} {
		if !strings.Contains(repo.issues[0].Body, want) {
			t.Errorf("the issue of the example lacks %q", want)
		}
	}
}

func TestSignalsPageNamesTheRules(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../docs/signals.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## Take it over", "## Rules", "At most 3 new issues a day", "10 signal issues are open", "## Personal data", "IP addresses"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}
