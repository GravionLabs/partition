package dispatcher

import (
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/github"
	"github.com/GravionLabs/partition/internal/protocol"
)

// What each of the three labels does with a setting, without a store.

func TestWhatASettingOfTheAcceptedLabelDoes(t *testing.T) {
	t.Parallel()
	type facts struct {
		p     events.AcceptedLabel
		issue github.RefineIssue
		labelFacts
	}
	for name, tt := range map[string]struct {
		change func(f *facts)
		want   string
	}{
		"a person accepts the text":  {func(*facts) {}, "release"},
		"the label in another case":  {func(f *facts) { f.issue.Labels = []string{"ACCEPTED"} }, "release"},
		"its release is not written": {func(f *facts) { f.own = true }, "wait"},
		"its release is written, whatever came after": {func(f *facts) {
			f.own, f.ended, f.newest, f.known, f.issue.Labels = true, events.IssueReleaseMarked, false, false, nil
		}, "accepted"},
		"its release ended for another text": {func(f *facts) { f.own, f.ended = true, events.IssueReleaseEnded }, "refused text_changed"},
		"its release ended for a closed issue": {func(f *facts) {
			f.own, f.ended, f.issue.State = true, events.IssueReleaseEnded, "closed"
		}, "refused closed"},
		"set again":                     {func(f *facts) { f.newest = false }, "left set_again"},
		"taken off":                     {func(f *facts) { f.issue.Labels = []string{"other"} }, "left taken_off"},
		"a closed issue":                {func(f *facts) { f.issue.State = "closed" }, "refused closed"},
		"the accepted label is another": {func(f *facts) { f.known = false }, "wait"},
		"a pull request":                {func(f *facts) { f.issue.Pull = true }, "refused pull_request"},
		"nobody knows who set it":       {func(f *facts) { f.setting.At = time.Time{} }, "refused unknown_setting"},
		"set before the switch":         {func(f *facts) { f.setting.Since = f.setting.At }, "refused set_before"},
		"set by an app":                 {func(f *facts) { f.setting.Person = false }, "refused not_a_person"},
		"no write access":               {func(f *facts) { f.setting.WriteAccess = false }, "refused no_write_access"},
		"edited after it":               {func(f *facts) { f.setting.EditedAt = f.setting.At.Add(time.Second) }, "refused text_changed"},
		"another text now":              {func(f *facts) { f.issue.Body = "other" }, "refused text_changed"},
		"another title now":             {func(f *facts) { f.issue.Title = "other" }, "refused text_changed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := facts{
				p:     events.AcceptedLabel{Label: "accepted", TextSHA256: protocol.TextSHA256("title", "body")},
				issue: github.RefineIssue{Title: "title", Body: "body", State: "open", Labels: []string{"accepted"}},
				labelFacts: labelFacts{newest: true, known: true, setting: flow.LabelSetting{
					At: start, Since: start.Add(-time.Hour), Person: true, WriteAccess: true}},
			}
			tt.change(&f)
			out, waits := judgeSetting(f.p, f.issue, f.labelFacts, &acceptedJudged{Outcome: labelAccepted})
			got := "release"
			switch {
			case waits && out == nil:
				got = "wait"
			case waits:
				got = "both"
			case out != nil && out.Reason != "":
				got = out.Outcome + " " + out.Reason
			case out != nil:
				got = out.Outcome
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAnAcceptedLabelThatIsOffOrAnotherOneWaits(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		accepting bool
		label     string
		want      bool
	}{
		"on":                       {true, "Accepted", false},
		"off":                      {true, "", true},
		"another label":            {true, "go", true},
		"a repository that is off": {false, "accepted", true},
	} {
		if got := labelWaits(events.AcceptedLabel{Label: "accepted"}, tt.accepting, tt.label); got != tt.want {
			t.Errorf("%s: waits %t", name, got)
		}
	}
}

func TestWhatARequestForAPlanDoes(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ started, newest, accepting, want bool }{
		"the newest starts":        {false, true, true, true},
		"it has its task":          {true, true, true, false},
		"a newer one replaces it":  {false, false, true, false},
		"a repository that is off": {false, true, false, false},
	} {
		if got := planStarts(tt.started, tt.newest, tt.accepting); got != tt.want {
			t.Errorf("%s: starts %t", name, got)
		}
	}
	for name, tt := range map[string]struct {
		step   string
		newest bool
		want   string
		over   bool
	}{
		"a task that goes on":        {flow.StepNew, true, "", false},
		"done":                       {flow.StepDone, true, "label_removed", true},
		"done, with a newer request": {flow.StepDone, false, "superseded", true},
		"failed":                     {flow.StepFailed, true, "failed", true},
		"dropped":                    {flow.StepDropped, false, "dropped", true},
	} {
		if got, over := planEnd(tt.step, tt.newest); got != tt.want || over != tt.over {
			t.Errorf("%s: %q, over %t", name, got, over)
		}
	}
}

func TestWhatARequestForABreakdownDoes(t *testing.T) {
	t.Parallel()
	asked := events.Breakdown{Repo: repo, Issue: 5}
	of := labeledIssue{repo, 5}
	first := breakdownStarted{Request: "first", Breakdown: asked}
	// The requests are first and, where it is the latest, second.
	log := func(latest string, started, closed []string) breakdownLog {
		l := breakdownLog{latest: map[labeledIssue]string{of: latest}, started: map[string]breakdownStarted{}, closed: map[string]bool{}}
		for _, request := range started {
			l.started[request] = breakdownStarted{Request: request, Breakdown: asked}
		}
		for _, request := range closed {
			l.closed[request] = true
		}
		return l
	}
	for name, tt := range map[string]struct {
		log  breakdownLog
		want bool
	}{
		"the newest asks":         {log("first", nil, nil), true},
		"it has its task":         {log("first", []string{"first"}, nil), false},
		"it is over":              {log("first", nil, []string{"first"}), false},
		"a newer one replaces it": {log("second", nil, nil), false},
	} {
		if got := tt.log.asks("first", asked); got != tt.want {
			t.Errorf("%s: asks %t", name, got)
		}
	}
	alone := log("first", []string{"first"}, nil)
	for name, tt := range map[string]struct {
		log           breakdownLog
		step, written string
		want          string
		over          bool
	}{
		"a task that goes on":                    {alone, flow.StepNew, "", "", false},
		"failed":                                 {alone, flow.StepFailed, "", "failed", true},
		"dropped":                                {alone, flow.StepDropped, "", "dropped", true},
		"done, its issues not written yet":       {alone, flow.StepDone, "", "", false},
		"done, its issues skipped":               {alone, flow.StepDone, EventBreakdownSkipped, "label_kept", true},
		"done, its issues written":               {alone, flow.StepDone, EventBreakdownWritten, "label_removed", true},
		"a newer request with its task":          {log("second", []string{"first", "second"}, []string{"second"}), flow.StepDone, EventBreakdownWritten, "superseded", true},
		"a newer request that is held back":      {log("second", []string{"first"}, nil), flow.StepDone, EventBreakdownWritten, "superseded", true},
		"a newer request that ended without one": {log("second", []string{"first"}, []string{"second"}), flow.StepDone, EventBreakdownWritten, "label_removed", true},
	} {
		if got, over := tt.log.end(first, tt.step, tt.written); got != tt.want || over != tt.over {
			t.Errorf("%s: %q, over %t", name, got, over)
		}
	}
}
