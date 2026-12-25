package config

import (
	"strings"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// kindFile is a file with one policy per kind, the routes of the kinds after
// those the test adds and in the wrong order.
func kindFile(routes ...Route) *File {
	f := &File{
		Repos:    []Repo{{Repo: "acme/widgets", User: "owner", Base: "main"}},
		Routes:   routes,
		policies: map[string]resolved{},
	}
	for _, name := range []string{"risky", "bug", "docs", "answers", "standard"} {
		f.policies[name] = resolved{flow: name}
	}
	return f
}

func allKindRoutes() []Route {
	return []Route{
		{Label: "flow:docs", Policy: "docs"}, {Label: "flow:bug", Policy: "bug"}, {Label: "flow:risky", Policy: "risky"},
		{Label: LabelResearch, Policy: "answers"}, {Label: flow.LabelReview, Policy: "answers"}, {Policy: "standard"},
	}
}

func TestTheStrictestKindLabelChoosesTheRoute(t *testing.T) {
	for want, labels := range map[string][]string{
		"risky": {"flow:docs", "flow:bug", "FLOW:Risky"},
		"bug":   {"flow:docs", "flow:bug"},
		"docs":  {"flow:docs"},
	} {
		f := kindFile(allKindRoutes()...)
		if refusal := f.KindRefusal("acme/widgets", labels, false); refusal != "" {
			t.Errorf("%q refused: %s", labels, refusal)
		}
		if got, _, _, err := f.Route("acme/widgets", labels); err != nil || got != want {
			t.Errorf("%q: route %q, %v, want %q", labels, got, err, want)
		}
	}
	// The stricter kind without a route takes the default, not the weaker one.
	f := kindFile(Route{Label: "flow:docs", Policy: "docs"}, Route{Policy: "standard"})
	if got, _, _, err := f.Route("acme/widgets", []string{"flow:docs", "flow:bug"}); err != nil || got != "standard" {
		t.Errorf("route %q, %v", got, err)
	}
}

func TestAReportKindGoesWithNoOtherKind(t *testing.T) {
	f := kindFile(allKindRoutes()...)
	for _, report := range []string{LabelResearch, flow.LabelReview} {
		for _, other := range kindLabels {
			if other == report {
				continue
			}
			refusal := f.KindRefusal("acme/widgets", []string{report, other, "needs:docker"}, true)
			if !strings.Contains(refusal, "`"+report+"`") || !strings.Contains(refusal, "`"+other+"`") || strings.Contains(refusal, "needs:") {
				t.Errorf("%s with %s: %q", report, other, refusal)
			}
		}
	}
}

func TestAKindWithoutARouteIsRefused(t *testing.T) {
	bare := kindFile(Route{Repo: "acme/other", Label: "flow:risky", Policy: "risky"}, Route{Policy: "standard"})
	// A route behind the default is never reached.
	shadowed := kindFile(append([]Route{{Policy: "standard"}}, allKindRoutes()...)...)
	for name, f := range map[string]*File{"without": bare, "shadowed": shadowed} {
		for _, label := range []string{"flow:risky", LabelResearch, flow.LabelReview} {
			refusal := f.KindRefusal("acme/widgets", []string{label}, true)
			if !strings.Contains(refusal, "no route") || !strings.Contains(refusal, label) {
				t.Errorf("%s, %s: %q", name, label, refusal)
			}
		}
		for _, label := range []string{"flow:bug", "flow:docs", "bug"} {
			if refusal := f.KindRefusal("acme/widgets", []string{label}, false); refusal != "" {
				t.Errorf("%s, %s refused: %s", name, label, refusal)
			}
		}
	}
}

func TestAReportKindNeedsACostLimit(t *testing.T) {
	f := kindFile(allKindRoutes()...)
	for _, label := range []string{LabelResearch, flow.LabelReview} {
		if refusal := f.KindRefusal("acme/widgets", []string{label}, false); refusal != CostLimitRefusal {
			t.Errorf("%s without: %q", label, refusal)
		}
		if refusal := f.KindRefusal("acme/widgets", []string{label}, true); refusal != "" {
			t.Errorf("%s with: %q", label, refusal)
		}
	}
}
