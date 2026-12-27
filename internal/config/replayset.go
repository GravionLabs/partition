package config

// A replay set names closed issues of a sandbox repository, each with the
// commit it started from (docs/replay.md).

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// MaxReplayIssues is the most issues of one replay set.
const MaxReplayIssues = 20

// ReplaySet is the file of a replay set.
type ReplaySet struct {
	Name string `yaml:"name"`
	// Repository is owner/name.
	Repository string        `yaml:"repository"`
	Issues     []ReplayIssue `yaml:"issues"`
}

// ReplayIssue is one issue of a replay set.
type ReplayIssue struct {
	Number int `yaml:"number"`
	// Commit is the full id of the commit the issue started from.
	Commit string `yaml:"commit"`
}

var fullCommit = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// LoadReplaySet reads and checks the file of a replay set. An error names the
// file and the place in it.
func LoadReplaySet(path string) (*ReplaySet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("replay set: %w", err)
	}
	set := &ReplaySet{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(set); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("replay set %s: %w", path, err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("replay set %s: more than one YAML document", path)
	}
	if err := set.check(issueLines(data)); err != nil {
		return nil, fmt.Errorf("replay set %s: %w", path, err)
	}
	return set, nil
}

// check refuses a set that is not complete; lines are those of its issues.
func (s *ReplaySet) check(lines []int) error {
	switch {
	case strings.TrimSpace(s.Name) == "":
		return errors.New("name: is required")
	case !validRepository(s.Repository):
		return fmt.Errorf("repository: %q is not a repository (owner/name)", s.Repository)
	case len(s.Issues) == 0 || len(s.Issues) > MaxReplayIssues:
		return fmt.Errorf("issues: names %d, not 1 to %d issues", len(s.Issues), MaxReplayIssues)
	}
	named := map[int]bool{}
	for i, issue := range s.Issues {
		place := func(key string) string {
			at := fmt.Sprintf("issues[%d].%s", i, key)
			if i < len(lines) {
				at += fmt.Sprintf(" (line %d)", lines[i])
			}
			return at
		}
		switch {
		case issue.Number < 1:
			return fmt.Errorf("%s: is required and at least 1", place("number"))
		case named[issue.Number]:
			return fmt.Errorf("%s: issue %d is named twice", place("number"), issue.Number)
		case !fullCommit.MatchString(issue.Commit):
			return fmt.Errorf("%s: %q is not a full commit id of 40 hex digits", place("commit"), issue.Commit)
		}
		named[issue.Number] = true
	}
	return nil
}

// issueLines returns the line each entry of issues begins on.
func issueLines(data []byte) []int {
	var doc struct {
		Issues []yaml.Node `yaml:"issues"`
	}
	// The strict read before reports what is wrong with the file.
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	lines := make([]int, len(doc.Issues))
	for i, node := range doc.Issues {
		lines[i] = node.Line
	}
	return lines
}
