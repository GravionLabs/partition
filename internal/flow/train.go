package flow

import "cmp"

// train are the rules of the merge train of the policy, nil for a direct merge.
func (p Policy) train() *TrainRules {
	if p.Merge != MergeTrain {
		return nil
	}
	return &TrainRules{Size: cmp.Or(p.TrainSize, DefaultTrainSize), WaitMinutes: cmp.Or(p.TrainWaitMinutes, DefaultTrainWaitMinutes)}
}
