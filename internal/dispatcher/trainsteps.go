package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/store"
)

// stepsKept is how many steps a train keeps. The search for the last green
// commit goes back 100 commits.
const stepsKept = 200

// merged notes the merge of a pull request. Its commit is a step until the train
// ends with it.
func (d *trainData) merged(pull int, commit string) {
	d.Last = commit
	if !slices.Contains(d.Merged, pull) {
		d.Merged = append(d.Merged, pull)
	}
	if !slices.Contains(d.Steps, commit) {
		d.Steps = append(d.Steps, commit)
	}
	d.Steps = d.Steps[max(len(d.Steps)-stepsKept, 0):]
}

// lastIsNoStep is called when the last commit of a build ends its train: it is
// judged by its own checks.
func (d *trainData) lastIsNoStep() {
	d.Steps = slices.DeleteFunc(d.Steps, func(c string) bool { return c == d.Last })
}

// trainRows is what TrainSteps reads of the store.
type trainRows interface {
	Trains(ctx context.Context) ([]store.TrainRow, error)
}

// TrainSteps returns the function that names the commits of a repository which a
// merge train made before its last one, by the record of the train. Only the
// last has the tree the train tested, so the others count as not tested.
func TrainSteps(s trainRows) func(ctx context.Context, repo string) (map[string]bool, error) {
	return func(ctx context.Context, repo string) (map[string]bool, error) {
		rows, err := s.Trains(ctx)
		if err != nil {
			return nil, err
		}
		steps := map[string]bool{}
		for _, row := range rows {
			if !strings.EqualFold(row.Repo, repo) {
				continue
			}
			var d struct {
				Steps []string `json:"steps"`
			}
			if err := json.Unmarshal(row.Data, &d); err != nil {
				return nil, fmt.Errorf("train of %s %s: %w", row.Repo, row.Base, err)
			}
			for _, commit := range d.Steps {
				steps[commit] = true
			}
		}
		return steps, nil
	}
}
