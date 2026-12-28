package dispatcher

import (
	"testing"

	"github.com/GravionLabs/partition/internal/config"
)

func TestTheSettingsOfAChangeover(t *testing.T) {
	t.Parallel()
	label := func(s string) *string { return &s }
	for name, c := range map[string]struct {
		accept, plan, instance *string
		back                   bool
		wantAccept, wantPlan   string
	}{
		"nothing set":              {},
		"another label":            {accept: label("ready"), plan: label("planme"), instance: label("agent:auto")},
		"own old names":            {accept: label("Agent:Auto"), plan: label("agent:plan"), wantAccept: "partition:auto", wantPlan: "partition:plan"},
		"old name of the instance": {instance: label("agent:auto"), wantAccept: "partition:auto"},
		"new names stay":           {accept: label("partition:auto"), plan: label("partition:plan"), instance: label("agent:auto")},
		"back":                     {accept: label("partition:auto"), plan: label("partition:plan"), back: true, wantAccept: "agent:auto", wantPlan: "agent:plan"},
		"back to what is old":      {instance: label("agent:auto"), back: true},
	} {
		t.Run(name, func(t *testing.T) {
			got := changeoverOf(config.Repo{Repo: "o/r", AcceptLabel: c.accept, PlanLabel: c.plan}, c.instance, c.back)
			want := Changeover{Repo: "o/r", AcceptLabel: c.wantAccept, PlanLabel: c.wantPlan}
			if got != want {
				t.Errorf("%+v, want %+v", got, want)
			}
		})
	}
}
