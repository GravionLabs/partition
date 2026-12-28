package dispatcher

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
)

// A review is not lost for the kind of a finding: the fix session is told the
// known kinds, and the read side and item show give them out.
func TestTheKindOfAFindingIsTakenShownAndToldToTheFix(t *testing.T) {
	t.Parallel()
	e := newReactEnv(t, ReactorOptions{})
	e.finish(e.toReview(), `{"verdict":"changes","commit":"`+headA+`","findings":[`+
		`{"text":"wrong total","path":"a.go","line":3,"kind":"wrong-behavior"},`+
		`{"text":"odd kind","kind":"style"},{"text":"a number","kind":7},{"text":"none"}]}`)
	e.react()

	server := e.env.worker("owner", "server", 1, repo)
	job := e.pull(server, 1)
	if job == nil || job.Session.Role != flow.RoleFix {
		t.Fatalf("job %+v, want a fix", job)
	}
	for _, want := range []string{"- [wrong-behavior] a.go:3: wrong total\n", "- odd kind\n", "- a number\n", "- none\n"} {
		if !strings.Contains(job.Session.Prompt, want) {
			t.Errorf("the fix lacks %q:\n%s", want, job.Session.Prompt)
		}
	}

	var shown strings.Builder
	if err := ShowItem(e.ctx, e.store, ref(7), &shown); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Review job-", ": changes\n", "- [wrong-behavior] a.go:3: wrong total\n", "- odd kind\n"} {
		if !strings.Contains(shown.String(), want) {
			t.Errorf("item show lacks %q:\n%s", want, shown.String())
		}
	}
	if err := ShowItem(e.ctx, e.store, ref(99), &shown); err == nil {
		t.Error("an item that does not exist is shown")
	}

	status, body := e.get(protocol.PathFindings+"?repo="+repo+"&number=7", e.readToken("owner", false))
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if err := protocol.ValidateReadFindings([]byte(body)); err != nil {
		t.Fatal(err)
	}
	var got protocol.ReadFindings
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	kinds := []protocol.FindingKind{}
	for _, f := range got.Reviews[0].Findings {
		kinds = append(kinds, f.Kind.Counted())
	}
	u := protocol.KindUnknown
	if !slices.Equal(kinds, []protocol.FindingKind{protocol.KindWrongBehavior, u, u, u}) || strings.Count(body, `"kind"`) != 1 {
		t.Errorf("%s", body)
	}
}
