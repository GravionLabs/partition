package dispatcher

import (
	"reflect"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func TestWhatFollowsForTheTaskOfAnIssueOfARun(t *testing.T) {
	t.Parallel()
	at := func(step string) *store.CauseTask { return &store.CauseTask{Step: step} }
	open, discarded := refineRun{}, refineRun{discarded: true}
	for name, tt := range map[string]struct {
		run  refineRun
		task *store.CauseTask
		off  bool
		want refineTaskStep
	}{
		"no task":                               {run: open, want: refineTaskStart},
		"no task, the repository off":           {run: open, off: true, want: refineTaskHeld},
		"no task, discarded":                    {run: discarded, want: refineTaskHeld},
		"running":                               {run: open, task: at(flow.StepRunning), want: refineTaskRuns},
		"running, the repository off":           {run: open, task: at(flow.StepRunning), off: true, want: refineTaskRuns},
		"running, discarded":                    {run: discarded, task: at(flow.StepRunning), want: refineTaskDrop},
		"done":                                  {run: open, task: at(flow.StepDone), want: refineTaskEnd},
		"failed":                                {run: open, task: at(flow.StepFailed), want: refineTaskEnd},
		"dropped, discarded":                    {run: discarded, task: at(flow.StepDropped), want: refineTaskEnd},
		"done and recorded":                     {run: refineRun{ended: map[int]refineRecord{7: {}}}, task: at(flow.StepDone), want: refineTaskOver},
		"done and recorded, of another's issue": {run: refineRun{ended: map[int]refineRecord{8: {}}}, task: at(flow.StepDone), want: refineTaskEnd},
	} {
		if got := tt.run.taskStep(7, tt.task, !tt.off); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}

func TestTheRecordOfAnEndedTaskOfARun(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		step, reason, verdict   string
		wantReason, wantVerdict string
	}{
		"done":                     {flow.StepDone, "", "changed", "", "changed"},
		"failed after a result":    {flow.StepFailed, "refused", "changed", "refused", ""},
		"dropped":                  {flow.StepDropped, "", "", "the task was dropped", ""},
		"dropped for a reason":     {flow.StepDropped, "by hand", "", "by hand", ""},
		"failed without a reason":  {flow.StepFailed, "", "", "", ""},
		"done with a given reason": {flow.StepDone, "why", "fine", "why", "fine"},
	} {
		got := refineRun{repo: repo, number: 2}.taskEnd(7, store.CauseTask{Step: tt.step}, tt.reason, tt.verdict)
		if got.Repo != repo || got.Run != 2 || got.Issue != 7 || got.Step != tt.step || got.Reason != tt.wantReason || got.Verdict != tt.wantVerdict {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestWhatFollowsFromTheEndsOfTheTasksOfARun(t *testing.T) {
	t.Parallel()
	two := []RefineTaken{{Number: 1}, {Number: 2}}
	done := refineRecord{Step: flow.StepDone, Verdict: protocol.RefinementFine}
	closed := refineRecord{Step: flow.StepDone, Verdict: protocol.RefinementClosed}
	failed, silent := refineRecord{Step: flow.StepFailed, Reason: "refused"}, refineRecord{Step: flow.StepFailed}
	for name, tt := range map[string]struct {
		ended              map[int]refineRecord
		discarded, running bool
		typ, outcome       string
		reasons            map[int]string
	}{
		"one runs":               {ended: map[int]refineRecord{1: done}, running: true},
		"one is not started":     {ended: map[int]refineRecord{1: done}},
		"all gave a result":      {ended: map[int]refineRecord{1: done, 2: done}, typ: "refine.ready"},
		"one gave a result":      {ended: map[int]refineRecord{1: failed, 2: done}, typ: "refine.ready"},
		"none gave a result":     {ended: map[int]refineRecord{1: failed, 2: silent}, typ: "refine.closed", outcome: "nothing_left", reasons: map[int]string{1: "refused", 2: "failed"}},
		"closed when read":       {ended: map[int]refineRecord{1: closed, 2: failed}, typ: "refine.closed", outcome: "nothing_left", reasons: map[int]string{1: "it was closed when its task read it", 2: "refused"}},
		"discarded":              {ended: map[int]refineRecord{1: done}, discarded: true, typ: "refine.closed", outcome: "discarded"},
		"discarded and one runs": {ended: map[int]refineRecord{1: done}, discarded: true, running: true},
	} {
		typ, record := refineRun{repo: repo, number: 1, issues: two, ended: tt.ended, discarded: tt.discarded}.afterTasks(tt.running)
		if typ != tt.typ || record.Outcome != tt.outcome || !reflect.DeepEqual(record.Reasons, tt.reasons) {
			t.Errorf("%s: %q %+v", name, typ, record)
		}
	}
}

func TestWhatFollowsFromTheAnswersOfARun(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)
	answer := func(id int64, ago time.Duration) refineReply {
		return refineReply{RefineComment: events.RefineComment{ID: id, At: now.Add(-ago)}}
	}
	rounds := func(steps ...string) map[int]store.CauseTask {
		out := map[int]store.CauseTask{}
		for i, step := range steps {
			out[i+1] = store.CauseTask{Step: step}
		}
		return out
	}
	old := []refineReply{answer(1, time.Hour)}
	worked := []refineAnswered{{Round: 1, Comments: []int64{1}}}
	failed := []refineAnswered{{Round: 1, Comments: []int64{1}, Failed: true}}
	var ten []string
	var tenRecorded []refineAnswered
	for round := 1; round <= 10; round++ {
		ten, tenRecorded = append(ten, flow.StepDone), append(tenRecorded, refineAnswered{Round: round})
	}
	for name, tt := range map[string]struct {
		answers  []refineReply
		tasks    map[int]store.CauseTask
		answered []refineAnswered
		off      bool
		record   int
		idle     bool
		start    []int64
	}{
		"old enough":                         {answers: old, start: []int64{1}},
		"two minutes old":                    {answers: []refineReply{answer(1, 2*time.Minute)}, start: []int64{1}},
		"the last one too young":             {answers: []refineReply{answer(1, time.Hour), answer(2, 2*time.Minute-time.Second)}},
		"the repository off":                 {answers: old, off: true},
		"a session works":                    {answers: old, tasks: rounds(flow.StepRunning)},
		"a session ended":                    {answers: old, tasks: rounds(flow.StepDone), record: 1},
		"a session failed":                   {answers: old, tasks: rounds(flow.StepFailed), record: 1},
		"worked in":                          {answers: old, tasks: rounds(flow.StepDone), answered: worked, idle: true},
		"a second answer":                    {answers: append(old, answer(2, time.Hour)), tasks: rounds(flow.StepDone), answered: worked, start: []int64{2}},
		"failed without a new answer":        {answers: old, tasks: rounds(flow.StepFailed), answered: failed, idle: true},
		"failed and a new answer takes both": {answers: append(old, answer(2, time.Hour)), tasks: rounds(flow.StepFailed), answered: failed, start: []int64{1, 2}},
		"the second session ended":           {answers: old, tasks: rounds(flow.StepDone, flow.StepDone), answered: worked, record: 2},
		"no more sessions":                   {answers: old, tasks: rounds(ten...), answered: tenRecorded, idle: true},
	} {
		got := answerStep(tt.answers, tt.tasks, tt.answered, !tt.off, now)
		var start []int64
		for _, a := range got.start {
			start = append(start, a.ID)
		}
		if got.record != tt.record || got.idle != tt.idle || !reflect.DeepEqual(start, tt.start) {
			t.Errorf("%s: record %d, idle %t, start %v", name, got.record, got.idle, start)
		}
	}
}

func TestWhetherAVersionIsLookedAtForADirectWrite(t *testing.T) {
	t.Parallel()
	done := refineRun{ended: map[int]refineRecord{7: {Step: flow.StepDone}}}
	failed := refineRun{ended: map[int]refineRecord{7: {Step: flow.StepFailed}}}
	for name, tt := range map[string]struct {
		run   refineRun
		log   refineShown
		waits bool
		want  refineWriteStep
	}{
		"its task has not ended":     {want: refineWriteNone},
		"its task failed":            {run: failed, want: refineWriteNone},
		"failed, answers made one":   {run: failed, log: refineShown{versions: map[int]refineShowRecord{7: {Text: &protocol.Refinement{}}}}, want: refineWriteLook},
		"its task is done":           {run: done, want: refineWriteLook},
		"written or left out":        {run: done, log: refineShown{writing: map[int]refineWriting{7: {done: &refineWriteRecord{}}}}, want: refineWriteNone},
		"begun":                      {run: done, log: refineShown{writing: map[int]refineWriting{7: {plan: &refineWriteRecord{}}}}, want: refineWriteLook},
		"released":                   {run: done, log: refineShown{released: map[int]bool{7: true}}, waits: true, want: refineWriteNone},
		"in an unfinished release":   {run: done, log: refineShown{asked: map[int]bool{7: true}}, want: refineWriteLater},
		"failed on GitHub just now":  {run: done, waits: true, want: refineWriteLater},
		"another issue in a release": {run: done, log: refineShown{asked: map[int]bool{8: true}}, want: refineWriteLook},
	} {
		if got := tt.run.writeStep(7, tt.log, tt.waits); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
}

func TestWhenTheCollectingIssueOfARunIsLookedAt(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 12, 0, 0, 0, time.UTC)
	open, discarded := refineRun{}, refineRun{discarded: true}
	for name, tt := range map[string]struct {
		run  refineRun
		read time.Time
		want bool
	}{
		"never read":                {open, time.Time{}, true},
		"read five minutes ago":     {open, now.Add(-5 * time.Minute), true},
		"read just before that":     {open, now.Add(-5*time.Minute + time.Second), false},
		"read just now, discarded ": {discarded, now, true},
	} {
		if got := tt.run.showDue(tt.read, now); got != tt.want {
			t.Errorf("%s: %t", name, got)
		}
	}
	version := map[int]refineShowRecord{7: {}}
	for name, tt := range map[string]struct {
		run  refineRun
		log  refineShown
		want bool
	}{
		"open, nothing shown":                   {open, refineShown{}, false},
		"discarded, nothing shown":              {discarded, refineShown{}, true},
		"discarded, a version recorded":         {discarded, refineShown{versions: version}, false},
		"discarded, the issue does not say so":  {discarded, refineShown{versions: version, collecting: 9, last: &refineShowRecord{}}, false},
		"discarded, the issue says so":          {discarded, refineShown{versions: version, collecting: 9, last: &refineShowRecord{Discarded: true}}, true},
		"discarded, the issue has no state yet": {discarded, refineShown{collecting: 9}, false},
	} {
		if got := tt.run.saidDiscarded(tt.log); got != tt.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

func TestWhatIsWrittenNextIntoTheCollectingIssue(t *testing.T) {
	t.Parallel()
	one := []refineAnswered{{Round: 1}}
	for name, tt := range map[string]struct {
		log            refineShown
		comments, body bool
	}{
		"never shown":             {refineShown{}, true, true},
		"shown as it is":          {refineShown{last: &refineShowRecord{BodySHA256: "a"}}, false, false},
		"another text":            {refineShown{last: &refineShowRecord{BodySHA256: "b"}}, false, true},
		"answers since":           {refineShown{last: &refineShowRecord{BodySHA256: "a"}, answered: one}, true, true},
		"the answers shown as is": {refineShown{last: &refineShowRecord{BodySHA256: "a", Rounds: 1}, answered: one}, false, false},
	} {
		if comments, body := tt.log.commentsDue(), tt.log.bodyDue("a"); comments != tt.comments || body != tt.body {
			t.Errorf("%s: comments %t, body %t", name, comments, body)
		}
	}
}
