package github

import (
	"net/http"
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

const autoList = "/issues?state=open&labels=agent%3Aauto&per_page=100"

func auto(string) config.Labels {
	return config.Labels{Accept: "agent:auto", Skip: []string{"interactive", "needs-decision"}}
}

// labeled sets issue 7 to the labels, listed under agent:auto, with a valid mark.
func (f *fake) labeled(labels ...string) {
	f.ready(body7)
	f.set("/issues/7", issueJSON(7, "open", body7, labels...))
	f.set(autoList, []m{issueJSON(7, "open", body7, labels...)})
	f.pulls()
}

func TestTheAcceptAndSkipLabelsDecideTheAcceptance(t *testing.T) {
	for name, c := range map[string]struct {
		labels []string
		want   []string
	}{
		"the accept label":           {labels: []string{"agent:auto"}, want: []string{accepted(hash7)}},
		"compared without case":      {labels: []string{"Agent:Auto"}, want: []string{accepted(hash7)}},
		"only ready":                 {labels: []string{"ready"}},
		"interactive":                {labels: []string{"agent:auto", "interactive"}},
		"a skip label in other case": {labels: []string{"agent:auto", "Needs-Decision"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.labeled(c.labels...)
			s, log := newSource(t, f)
			s.UseLabels(auto)
			if code := deliver(t, s, "issues", "issues_labeled.json", secret); code != http.StatusOK {
				t.Fatalf("code %d", code)
			}
			equal(t, log.keys(), c.want...)
			reconcile(t, s)
			equal(t, log.keys(), c.want...)
		})
	}
}

func TestTheDefaultLabelsSkip(t *testing.T) {
	for _, skip := range []string{"interactive", "needs-decision", "Needs-Refinement"} {
		f := newFake(t)
		f.ready(body7, skip)
		f.pulls()
		s, log := newSource(t, f)
		reconcile(t, s)
		equal(t, log.keys())
	}
}

func TestTheReadyMarkIsRequiredWithAnyAcceptLabel(t *testing.T) {
	f := newFake(t)
	f.labeled("agent:auto")
	f.set("/issues/7/comments?per_page=100", []m{})
	s, log := newSource(t, f)
	s.UseLabels(auto)
	reconcile(t, s)
	equal(t, log.keys())
}

func TestTheLabelsWithdrawAnAcceptance(t *testing.T) {
	for name, labels := range map[string][]string{
		"accept label lost": {"ready"},
		"skip label":        {"agent:auto", "interactive"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.labeled("agent:auto")
			s, log := newSource(t, f)
			s.UseLabels(auto)
			reconcile(t, s)
			f.set("/issues/7", issueJSON(7, "open", body7, labels...))
			f.set(autoList, []m{})
			reconcile(t, s)
			equal(t, log.keys(), accepted(hash7), withdrawn(hash7))
		})
	}
}

func TestADefaultSkipLabelTakesAnAcceptanceBack(t *testing.T) {
	for _, skip := range []string{"interactive", "needs-decision", "needs-refinement"} {
		t.Run(skip, func(t *testing.T) {
			f := newFake(t)
			f.labeled("ready")
			f.set("/issues?state=open&labels=ready&per_page=100", []m{issueJSON(7, "open", body7, "ready")})
			s, log := newSource(t, f)
			reconcile(t, s)
			f.set("/issues/7", issueJSON(7, "open", body7, "ready", skip))
			reconcile(t, s)
			equal(t, log.keys(), accepted(hash7), withdrawn(hash7))
		})
	}
}

func TestThePinaxReaderFiltersByTheAcceptLabel(t *testing.T) {
	f := newFake(t)
	f.labeled("agent:auto")
	p := newFakePinax(t)
	p.list(listed(7, []string{"Agent:Auto"}), listed(8, []string{"ready"}))
	s, log, _ := pinaxSource(t, f, Pinax{})
	s.UseLabels(auto)

	reconcile(t, s)

	equal(t, log.keys(), accepted(hash7))
	if n := f.count("GET /repos/" + repo + "/issues/8"); n != 0 {
		t.Errorf("%d reads of an issue without the accept label: %q", n, f.calls)
	}
}
