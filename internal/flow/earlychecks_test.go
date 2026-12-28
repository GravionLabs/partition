package flow_test

import (
	"encoding/json"
	"testing"

	"github.com/GravionLabs/partition/internal/flow"
)

// Checks may complete before the implement session names its pull request. Those
// of the head it names are known then, those of another commit are not.
func TestChecksBeforeTheResultCountForTheirHeadOnly(t *testing.T) {
	for head, want := range map[string]string{commitA: "success", commitB: ""} {
		r, _ := newRunOf(t, flow.Default{}, flow.DefaultPolicy("owner", "main"))
		r.event(flow.EventChecksCompleted, `{"pull":12,"head":"`+head+`","conclusion":"success"}`)
		r.implemented("")
		var state struct {
			Checks string
			Early  map[string]string `json:"early_checks"`
		}
		if err := json.Unmarshal(r.item.State, &state); err != nil {
			t.Fatal(err)
		}
		if state.Checks != want || len(state.Early) != 0 {
			t.Errorf("checks of %s: %+v, want %q and nothing early", head, state, want)
		}
	}
}
