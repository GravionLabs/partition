package update

import (
	"context"
	"strings"
	"testing"
)

func TestWithdrawalReadsTheMarkAndTheReason(t *testing.T) {
	t.Parallel()
	note := WithdrawnMark + "\nText.\n\nReason:\n\n````\nit drops #\u200b3\n```\nrows\n````\n\n" + WithdrawnEnd + "\nOld notes."
	for name, c := range map[string]struct {
		body, reason string
		withdrawn    bool
	}{
		"no mark":            {"## Notes\n", "", false},
		"mark not first":     {"Notes\n" + WithdrawnMark, "", false},
		"mark by hand":       {WithdrawnMark + "\r\nbroken", "", true},
		"note":               {note, "it drops #3\n```\nrows", true},
		"edited in the web":  {strings.ReplaceAll(note, "\n", "\r\n"), "it drops #3\n```\nrows", true},
		"reason of the text": {WithdrawnMark + "\n" + WithdrawnEnd + "\n\nReason:\n\n```\nold\n```", "", true},
	} {
		if reason, withdrawn := Withdrawal(c.body); reason != c.reason || withdrawn != c.withdrawn {
			t.Errorf("%s: %q, %v", name, reason, withdrawn)
		}
	}
}

func TestCompare(t *testing.T) {
	t.Parallel()
	ordered := []string{"0.9.0", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1",
		"1.0.0", "1.2.0", "1.10.0", "2.0.0", "99999999999999999999.0.0"}
	for i, a := range ordered {
		for j, b := range ordered {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := Compare(a, b); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestInstallRefusesAWithdrawnRelease(t *testing.T) {
	t.Parallel()
	u, release := installed(t)
	release.Withdrawn = true
	for _, force := range []bool{false, true} {
		if _, err := u.Install(context.Background(), release, force); err == nil || !strings.Contains(err.Error(), "withdrawn") {
			t.Errorf("force %v: %v", force, err)
		}
	}
	wantUnchanged(t, u.Path)
}
