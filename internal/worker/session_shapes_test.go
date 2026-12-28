package worker

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

func TestASessionReportsOnACandidate(t *testing.T) {
	s := protocol.Session{Role: "candidate", ResultSchema: protocol.ResultCandidateReport}
	if got := instructions(s, "/r.json", time.Now(), ""); !strings.Contains(got, `"criteria"`) || !strings.Contains(got, `"faults"`) {
		t.Errorf("instructions: %s", got)
	}
	path := filepath.Join(t.TempDir(), "result.json")
	written := `{"commit":"` + strings.Repeat("a", 40) + `","items":[],"faults":[],"summary":"Tried."}`
	if err := os.WriteFile(path, []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}
	result, summary, err := readResult(path, s.ResultSchema, (*credential)(nil).clean)
	if err != nil || summary != "Tried." || strings.Contains(string(result), "summary") {
		t.Errorf("%s, %q, %v", result, summary, err)
	}
}

func TestASessionReportsOnAProject(t *testing.T) {
	s := protocol.Session{Role: "project-review", ResultSchema: protocol.ResultProjectReview}
	if got := instructions(s, "/r.json", time.Now(), ""); !strings.Contains(got, `"part"`) || !strings.Contains(got, `"projects"`) {
		t.Errorf("instructions: %s", got)
	}
	path := filepath.Join(t.TempDir(), "result.json")
	written := `{"report":{"summary":"s","findings":[],"projects":[],"sources":[],"untried":[]},"summary":"Looked."}`
	if err := os.WriteFile(path, []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}
	result, summary, err := readResult(path, s.ResultSchema, (*credential)(nil).clean)
	if err != nil || summary != "Looked." || protocol.ValidateResult(s.ResultSchema, result) != nil {
		t.Errorf("%s, %q, %v", result, summary, err)
	}
}

func TestASessionRefinesAnIssue(t *testing.T) {
	s := protocol.Session{Role: "refine", ResultSchema: protocol.ResultRefinement}
	if got := instructions(s, "/r.json", time.Now(), ""); !strings.Contains(got, `"text_sha256"`) || !strings.Contains(got, `"questions"`) {
		t.Errorf("instructions: %s", got)
	}
	path := filepath.Join(t.TempDir(), "result.json")
	written := `{"verdict":"fine","text_sha256":"` + strings.Repeat("a", 64) + `","title":"t","body":"b","blockers":[],` +
		`"size":"S","same_files":[],"questions":[],"summary":"Looked."}`
	if err := os.WriteFile(path, []byte(written), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readResult(path, s.ResultSchema, (*credential)(nil).clean); err == nil || !strings.Contains(err.Error(), "verdict: fine") {
		t.Errorf("err = %v", err)
	}
}

func TestShapesNameTheLimitOfASplit(t *testing.T) {
	want := "(optional, 2 to " + strconv.Itoa(protocol.MaxRefinementParts) + ")"
	for _, schema := range []string{protocol.ResultRefinement, protocol.ResultRefineAnswers} {
		if got := shapes[schema]; !strings.Contains(got, `"parts"`) || !strings.Contains(got, want) {
			t.Errorf("%s: no %q in %s", schema, want, got)
		}
	}
}

func TestASessionOfAProjectReviewIsToldOfTheStructure(t *testing.T) {
	s := protocol.Session{Role: "project-review", ResultSchema: protocol.ResultProjectReview}
	if got := instructions(s, "/r.json", time.Now(), ""); !strings.Contains(got, `"structure" (at most 5 of "structure")`) {
		t.Errorf("instructions: %s", got)
	}
}

func TestASessionSaysThatItCannotDeliver(t *testing.T) {
	s := protocol.Session{Role: "implement", ResultSchema: protocol.ResultPullRequest}
	if got := instructions(s, "/r.json", time.Now(), ""); !strings.Contains(got, `"number"`) || !strings.Contains(got, `"blocked"`) {
		t.Errorf("instructions: %s", got)
	}
	for written, want := range map[string]string{
		`{"blocked":"The release is missing.","summary":"Stopped."}`: `{"blocked":"The release is missing."}`,
		`{"summary":"Stopped."}`:                                     "",
		`{"blocked":"","summary":"Stopped."}`:                        "",
	} {
		path := filepath.Join(t.TempDir(), "result.json")
		if err := os.WriteFile(path, []byte(written), 0o600); err != nil {
			t.Fatal(err)
		}
		result, summary, err := readResult(path, s.ResultSchema, (*credential)(nil).clean)
		if string(result) != want || (err == nil) != (want != "") || (want != "" && summary != "Stopped.") {
			t.Errorf("%s: %s, %q, %v", written, result, summary, err)
		}
	}
}
