// The labels of partition are named partition:<action>. Each had the name
// agent:<action> before, which counts as the same label until the changeover of
// a repository ends (old_labels_ended).

package config

import (
	"slices"
	"strings"
)

// renamed holds the new and the old name of each renamed label. agent:handover
// keeps its name.
var renamed = [][2]string{
	{"partition:auto", "agent:auto"},
	{"partition:plan", "agent:plan"},
	{ProposalLabel, "agent:proposal"},
}

// RenamedLabels returns the new and the old name of each renamed label.
func RenamedLabels() [][2]string { return slices.Clone(renamed) }

// OtherName returns the old name of a label that has its new one, with old, or
// else the new name of a label that has its old one. It reports false for a
// label that has no such other name.
func OtherName(label string, old bool) (string, bool) {
	from, to := 1, 0
	if old {
		from, to = 0, 1
	}
	for _, pair := range renamed {
		if strings.EqualFold(label, pair[from]) {
			return pair[to], true
		}
	}
	return "", false
}

// LabelNames returns the names under which label counts, the one partition
// writes first. Either name of a renamed label gives both, or with ended the new
// one only; any other label has no second name.
func LabelNames(label string, ended bool) []string {
	for _, pair := range renamed {
		if strings.EqualFold(label, pair[0]) || strings.EqualFold(label, pair[1]) {
			if ended {
				return []string{pair[0]}
			}
			return []string{pair[0], pair[1]}
		}
	}
	return []string{label}
}

// Accepts returns the names of the accept label, the one partition writes first.
func (l Labels) Accepts() []string {
	if l.Previous == "" {
		return []string{l.Accept}
	}
	return []string{l.Accept, l.Previous}
}

// WithAccept is l with label as the accept label, under its names.
func (l Labels) WithAccept(label string, ended bool) Labels {
	names := LabelNames(label, ended)
	l.Accept, l.Previous = names[0], ""
	if len(names) > 1 {
		l.Previous = names[1]
	}
	return l
}

// OldLabelsEnded reports whether the old names of the labels no longer count in
// a repository.
func (f *File) OldLabelsEnded(repo string) bool {
	return slices.ContainsFunc(f.Repos, func(r Repo) bool { return r.OldLabelsEnded && strings.EqualFold(r.Repo, repo) })
}

// ProposalLabels returns the names under which a proposal of a repository is
// found.
func (f *File) ProposalLabels(repo string) []string {
	return LabelNames(ProposalLabel, f.OldLabelsEnded(repo))
}
