package config

// The kinds of work a label of an issue chooses (ADR 0012): which one holds,
// and which labels refuse an issue.

import (
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
)

// The labels that choose a kind of work, besides flow.LabelReview.
const (
	LabelRisky    = "flow:risky"
	LabelBug      = "flow:bug"
	LabelDocs     = "flow:docs"
	LabelResearch = "flow:research"
)

// kindLabels are the five, the stricter of the first three first.
var kindLabels = []string{LabelRisky, LabelBug, LabelDocs, LabelResearch, flow.LabelReview}

func hasLabel(labels []string, name string) bool {
	return slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, name) })
}

// kindsOf returns the kind labels among labels, in the order of kindLabels.
func kindsOf(labels []string) []string {
	var out []string
	for _, kind := range kindLabels {
		if hasLabel(labels, kind) {
			out = append(out, kind)
		}
	}
	return out
}

// strictest drops the labels of the kinds a stricter one of the labels wins
// over: flow:risky over flow:bug over flow:docs.
func strictest(labels []string) []string {
	var drop []string
	switch {
	case hasLabel(labels, LabelRisky):
		drop = []string{LabelBug, LabelDocs}
	case hasLabel(labels, LabelBug):
		drop = []string{LabelDocs}
	default:
		return labels
	}
	return slices.DeleteFunc(slices.Clone(labels), func(l string) bool { return hasLabel(drop, l) })
}

// CostLimitRefusal says why a research or review issue without a usable line of
// its cost limit is not accepted.
const CostLimitRefusal = "a research or review issue needs a line `Cost limit: <amount> USD` with an amount above zero"

// KindRefusal says why an issue of a repository with these labels is not
// accepted, empty when it is. costLimit says that its text has a cost limit.
func (f *File) KindRefusal(repo string, labels []string, costLimit bool) string {
	kinds := kindsOf(labels)
	if len(kinds) == 0 {
		return ""
	}
	report := func(kind string) bool { return kind == LabelResearch || kind == flow.LabelReview }
	if len(kinds) > 1 && slices.ContainsFunc(kinds, report) {
		return "the labels `" + strings.Join(kinds, "`, `") + "` cannot be on one issue: `" + LabelResearch + "` and `" +
			flow.LabelReview + "` go with no other label of a kind of work, so remove all labels of kinds but one"
	}
	// Without its route the kind would be dropped, and the issue would get
	// less than it asks.
	kind := kinds[0]
	if kind == LabelRisky || report(kind) {
		if route := f.routeOf(repo, strictest(labels)); route == nil || !strings.EqualFold(route.Label, kind) {
			return "no route of `partition.yaml` gives this repository's issues with the label `" + kind + "` their flow"
		}
	}
	if report(kind) && !costLimit {
		return CostLimitRefusal
	}
	return ""
}
