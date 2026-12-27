package config

import (
	"fmt"
	"slices"
	"strings"
)

// The defaults of the settings of code scanning issues.
const (
	DefaultCodeScanningSeverity = "high"
	DefaultCodeScanningDays     = 7
	DefaultCodeScanningLabel    = "security"
	// MaxCodeScanningDays is the longest an alert is left.
	MaxCodeScanningDays = 365
)

// Severities are the severities of code scanning alerts, the lowest first.
var Severities = []string{"low", "medium", "high", "critical"}

// SeverityRank orders the severities; 0 for what is none of them.
func SeverityRank(severity string) int { return slices.Index(Severities, severity) + 1 }

// CodeScanning is the section code_scanning of a repository. With it the
// dispatcher writes one issue for the code scanning alerts that stayed open.
type CodeScanning struct {
	// Severity is the lowest severity that counts; empty is
	// DefaultCodeScanningSeverity.
	Severity string `yaml:"severity" json:"severity,omitempty"`
	// Days is how long an alert stays open before it counts; nil is
	// DefaultCodeScanningDays.
	Days *int `yaml:"days" json:"days,omitempty"`
	// Label is the label of the issue; nil is DefaultCodeScanningLabel.
	Label *string `yaml:"label" json:"label,omitempty"`
}

// WithDefaults fills in what is not set.
func (c CodeScanning) WithDefaults() CodeScanning {
	if c.Severity == "" {
		c.Severity = DefaultCodeScanningSeverity
	}
	days, label := DefaultCodeScanningDays, DefaultCodeScanningLabel
	if c.Days != nil {
		days = *c.Days
	}
	if c.Label != nil {
		label = *c.Label
	}
	c.Days, c.Label = &days, &label
	return c
}

// checkCodeScanning checks the section; labels are the accept and skip labels
// of the repository. The label of the issue must release and start nothing.
func (r Repo) checkCodeScanning(key string, labels Labels) error {
	if r.CodeScanning == nil {
		return nil
	}
	key += ".code_scanning"
	c := r.CodeScanning.WithDefaults()
	name := *c.Label
	is := func(other string) bool { return strings.EqualFold(name, other) }
	switch {
	case SeverityRank(c.Severity) == 0:
		return fmt.Errorf("%s.severity: %q is none of %s", key, c.Severity, strings.Join(Severities, ", "))
	case *c.Days < 1 || *c.Days > MaxCodeScanningDays:
		return fmt.Errorf("%s.days: %d is not between 1 and %d", key, *c.Days, MaxCodeScanningDays)
	case strings.TrimSpace(name) == "":
		return fmt.Errorf("%s.label: is empty", key)
	case slices.ContainsFunc(labels.Accepts(), is):
		return fmt.Errorf("%s.label: %q is the accept label, which would release the issue", key, name)
	case r.PlanIssues && slices.ContainsFunc(r.planLabels(), is):
		return fmt.Errorf("%s.label: %q is the plan label, which would plan the issue", key, name)
	case r.BreakdownIssues && is(r.breakdownLabel()):
		return fmt.Errorf("%s.label: %q is the breakdown label, which would break the issue down", key, name)
	case r.RefineIssues && is(r.refineLabel()):
		return fmt.Errorf("%s.label: %q is the refine label, which would release the issue", key, name)
	}
	return nil
}

// CodeScanning returns the settings of the code scanning issues of a
// repository, with the defaults filled in; false when it has none or is not
// listed.
func (f *File) CodeScanning(repo string) (CodeScanning, bool) {
	i := slices.IndexFunc(f.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, repo) })
	if i < 0 || f.Repos[i].CodeScanning == nil {
		return CodeScanning{}, false
	}
	return f.Repos[i].CodeScanning.WithDefaults(), true
}

// CodeScanningRepositories returns the names of the repositories with
// code_scanning.
func (f *File) CodeScanningRepositories() []string {
	var names []string
	for _, r := range f.Repos {
		if r.CodeScanning != nil {
			names = append(names, r.Repo)
		}
	}
	return names
}
