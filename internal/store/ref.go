package store

import (
	"database/sql/driver"
	"fmt"
	"strconv"
	"strings"
)

// Kind tells an item of an accepted issue from a task, a session that delivers
// no issue (ADR 0006). Both have numbers of their own, so the kind is part of
// every key of an item.
type Kind string

const (
	// KindIssue is the zero value: a reference built from a GitHub number is
	// that of an issue. The database calls it "issue".
	KindIssue Kind = ""
	KindTask  Kind = "task"
)

// issueKindName is the name of KindIssue in the database.
const issueKindName = "issue"

// taskPrefix stands before the number of a task where an item is written.
const taskPrefix = "task-"

// Value implements driver.Valuer: the kind as a query parameter.
func (k Kind) Value() (driver.Value, error) {
	switch k {
	case KindIssue:
		return issueKindName, nil
	case KindTask:
		return string(k), nil
	}
	return nil, fmt.Errorf("store: unknown kind %q", string(k))
}

// Scan implements sql.Scanner.
func (k *Kind) Scan(src any) error {
	switch src {
	case issueKindName:
		*k = KindIssue
	case string(KindTask):
		*k = KindTask
	default:
		return fmt.Errorf("store: unknown kind %v", src)
	}
	return nil
}

// ItemRef names an item: a repository (owner/name), a number in it and the kind
// that says which numbers these are.
type ItemRef struct {
	Repo   string
	Number int
	Kind   Kind
}

// Name is the item within its repository: n for an issue, task-n for a task.
func (r ItemRef) Name() string {
	if r.Kind == KindTask {
		return taskPrefix + strconv.Itoa(r.Number)
	}
	return strconv.Itoa(r.Number)
}

// String writes owner/repo#n for an issue and owner/repo#task-n for a task.
// Keys of events and advisory locks are built from it, so the two never meet.
func (r ItemRef) String() string { return r.Repo + "#" + r.Name() }

// ParseItemRef reads owner/repo#n and owner/repo#task-n.
func ParseItemRef(text string) (ItemRef, error) {
	repo, number, ok := strings.Cut(text, "#")
	kind := KindIssue
	if rest, task := strings.CutPrefix(number, taskPrefix); task {
		kind, number = KindTask, rest
	}
	n, err := strconv.Atoi(number)
	if !ok || err != nil || n < 1 || !repoPattern.MatchString(repo) {
		return ItemRef{}, fmt.Errorf("%q is not an item, want <owner/repo>#<number> or <owner/repo>#task-<number>", text)
	}
	return ItemRef{Repo: repo, Number: n, Kind: kind}, nil
}
