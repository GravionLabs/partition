package store

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// A bug issue can name any number that fits 64 bits as its cause.
func TestRecordsReadsACauseAboveTheRangeOfItemNumbers(t *testing.T) {
	e := newEnv(t)
	const repo, merged = "GravionLabs/partition", "pull_request.merged"
	add := func(key, typ string, item *ItemRef, payload string) {
		t.Helper()
		if _, _, err := e.store.AppendEvent(e.ctx, NewEvent{Source: SourceGitHub, Key: key, Type: typ,
			Item: item, Payload: json.RawMessage(payload)}); err != nil {
			t.Fatal(err)
		}
	}
	add("merged", merged, &ItemRef{Repo: repo, Number: 7}, `{}`)
	for i, cause := range []int64{7, 3000000000} {
		add(fmt.Sprint("defect/", i), EventDefectReported, nil,
			fmt.Sprintf(`{"repo":%q,"issue":%d,"item":%d}`, repo, 20+i, cause))
	}
	records, err := e.store.Records(e.ctx, start.Add(-time.Hour), start.Add(time.Hour), "", []string{merged}, SourceGitHub, nil, nil, ReviewQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(records.Defects) != 2 || len(records.CauseEvents) != 1 || records.CauseEvents[0].Item.Number != 7 {
		t.Errorf("defects %d, cause events %+v, want 2 and the merge of #7", len(records.Defects), records.CauseEvents)
	}
}
