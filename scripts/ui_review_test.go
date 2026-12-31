package scripts_test

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// uiReview runs scripts/ui-review.mjs and gives its two outputs and its status.
func uiReview(t *testing.T, args ...string) (stdout, stderr string, status int) {
	t.Helper()
	for _, tool := range []string{"node", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	var out, errs strings.Builder
	cmd := exec.Command("node", append([]string{"ui-review.mjs"}, args...)...)
	cmd.Stdout, cmd.Stderr = &out, &errs
	var exit *exec.ExitError
	if err := cmd.Run(); errors.As(err, &exit) {
		status = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), errs.String(), status
}

// picturedPages are the pages scripts/screenshots.sh names.
func picturedPages(t *testing.T) []string {
	t.Helper()
	out, _ := exec.Command("bash", "screenshots.sh", "help").CombinedOutput()
	_, names, found := strings.Cut(strings.TrimSpace(string(out)), "the pages are: ")
	if !found {
		t.Fatalf("screenshots.sh names no pages: %s", out)
	}
	return strings.Fields(names)
}

func TestUIReviewHasThePagesOfTheScreenshots(t *testing.T) {
	t.Parallel()
	out, errs, status := uiReview(t, "--list")
	if status != 0 {
		t.Fatalf("status %d: %s", status, errs)
	}
	if got, want := strings.Fields(out), picturedPages(t); !slices.Equal(got, want) || len(want) < 10 {
		t.Errorf("pages %v, want %v", got, want)
	}
	// A dialog is opened on a page of the list.
	dialogs, err := os.ReadFile("ui-review/dialogs.mjs")
	if err != nil {
		t.Fatal(err)
	}
	named := regexp.MustCompile(`page: '([^']+)'`).FindAllStringSubmatch(string(dialogs), -1)
	if len(named) == 0 {
		t.Fatal("no page in ui-review/dialogs.mjs")
	}
	for _, m := range named {
		if !slices.Contains(picturedPages(t), m[1]) {
			t.Errorf("ui-review/dialogs.mjs names %q, which is no page", m[1])
		}
	}
}

// The name is refused before anything is started.
func TestUIReviewRefusesAnUnknownPage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"nothing"}, {"board", "nothing"}} {
		_, errs, status := uiReview(t, args...)
		if status != 2 || !strings.Contains(errs, `no page "nothing"; the pages are: `) || !strings.Contains(errs, " board ") {
			t.Errorf("%v: status %d: %s", args, status, errs)
		}
	}
}
