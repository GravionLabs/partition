package protocol

import "testing"

// The mode of #1051 is gone; what a session of it sent is still stored and read.
func TestTheEventsOfASessionOfARemovedModeStayReadable(t *testing.T) {
	const head = `"v":1,"ts":"2026-12-27T18:00:00Z","run":"job-1","tone":"info"`
	body := `{"protocol_version":1,"lease_id":"lease-1","fencing_token":1,"events":[` +
		`{"id":"a","event":{` + head + `,"seq":1,"type":"run.started","profiles":["partition@1"],"host":{"partition.worker":"server"}}},` +
		`{"id":"b","event":{` + head + `,"seq":2,"type":"progress","done":1,"total":2,"label":"session running"}},` +
		`{"id":"c","event":{` + head + `,"seq":3,"type":"run.finished","outcome":"succeeded","text":"The session without tools gave its result."}}]}`
	var req EventsRequest
	if err := Decode([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	if len(req.Events) != 3 {
		t.Errorf("events %+v", req.Events)
	}
}
