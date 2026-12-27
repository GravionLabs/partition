package flow

import "encoding/json"

// RepairsBase reports whether the state of an item is that of one whose repair
// session looks at a red base, so that its result may name the issue that
// repairs it.
func RepairsBase(state []byte) bool {
	var st defaultState
	if json.Unmarshal(state, &st) != nil {
		return false
	}
	return st.Job != nil && st.Job.Role == RoleRepair && st.Repair != nil && st.Repair.Cause == causeBase
}
