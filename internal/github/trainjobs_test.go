package github

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/events"
)

func TestTheFailedJobsOfARun(t *testing.T) {
	job := func(name, conclusion string) string {
		return fmt.Sprintf(`{"name":%q,"conclusion":%q}`, name, conclusion)
	}
	var many, first []string
	for i := range events.MaxFailedChecks + 5 {
		many = append(many, job(fmt.Sprint("job ", i), "failure"))
		if i < events.MaxFailedChecks {
			first = append(first, fmt.Sprint("job ", i))
		}
	}
	for name, c := range map[string]struct{ jobs, want []string }{
		"only those that failed": {[]string{job("go", "success"), job("browser", "failure"), job("web", "timed_out"),
			job("lint", "cancelled"), job("site", "skipped"), `{"name":"runs","conclusion":null}`}, []string{"browser", "web"}},
		"a name once": {[]string{job("go", "failure"), job("go", "failure")}, []string{"go"}},
		"bounded":     {many, first},
		"none":        {nil, nil},
	} {
		client, _ := trainServer(t, map[string]func(http.ResponseWriter){
			"GET /repos/o/r/actions/runs/9/jobs": reply(http.StatusOK, `{"jobs":[`+strings.Join(c.jobs, ",")+`]}`),
		})
		got, err := NewTrains(client).FailedJobs(context.Background(), "o/r", "https://github.com/o/r/actions/runs/9")
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
}

func TestTheFailedJobsOfARunThatCannotBeRead(t *testing.T) {
	client, _ := trainServer(t, nil)
	for _, run := range []string{"https://github.com/o/r/actions/runs/9", "https://github.com/o/r", ""} {
		if got, err := NewTrains(client).FailedJobs(context.Background(), "o/r", run); err == nil || got != nil {
			t.Errorf("%q: %q, %v, want an error", run, got, err)
		}
	}
}
