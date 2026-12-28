package train

import (
	"fmt"
	"slices"
	"strings"
)

// known returns the failure of the tree, when it failed twice since the train
// left. The tree is the proof: which pull requests made it does not count.
func (t *Train) known(tree string) (FailedTree, bool) {
	i := slices.IndexFunc(t.Known, func(k FailedTree) bool { return tree != "" && k.Tree == tree })
	if i < 0 {
		return FailedTree{}, false
	}
	return t.Known[i], true
}

// failedTwice goes on after the checks of the first group failed twice: one
// pull request is at fault, several are split. From is the build in which they
// failed when that is an earlier one, else 0.
func (m *machine) failedTwice(checks []string, from int) {
	t := m.s.Train
	if len(t.Groups[0]) == 1 {
		c := t.Groups[0][0]
		t.Groups[0] = nil
		m.say(Decision{Kind: DecisionLeftOut, Code: CodeRed, Pull: c.Pull, Head: c.Head,
			Checks: slices.Clone(checks), Reason: redReason(checks, from)})
		m.remember(c.Pull)
		m.close(CodeRed)
		m.next(CodeNextHalf)
		return
	}
	half := (len(t.Groups[0]) + 1) / 2
	first, second := t.Groups[0][:half:half], t.Groups[0][half:]
	t.Groups = append([][]Car{first, second}, t.Groups[1:]...)
	m.close(CodeSplit)
	m.build(CodeSplit, "The checks failed twice, so the first half is tested by itself.")
}

// redReason says why a pull request that is alone on its train is at fault.
func redReason(checks []string, from int) string {
	what := "The checks"
	if len(checks) > 0 {
		what += " " + strings.Join(checks, ", ")
	}
	if from > 0 {
		return fmt.Sprintf("%s failed twice in train %d, on the same tree as with this pull request alone.", what, from)
	}
	return what + " failed twice with this pull request alone."
}
