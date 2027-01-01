package protocol

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// readSide returns the text of the section "Read side" of docs/protocol.md.
func readSide(t *testing.T) string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "\n## Read side\n")
	if !ok {
		t.Fatal("docs/protocol.md has no section Read side")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	return section
}

func TestTheDocumentedReadMessagesAreValid(t *testing.T) {
	section := readSide(t)
	state := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindStringSubmatch(section)
	if state == nil {
		t.Fatal("no example of the state")
	}
	if err := ValidateReadState([]byte(state[1])); err != nil {
		t.Error(err)
	}
	events := regexp.MustCompile("(?m)^data: (.*)$").FindAllStringSubmatch(section, -1)
	if len(events) == 0 {
		t.Fatal("no example of an event")
	}
	for _, e := range events {
		if err := ValidateReadEvent([]byte(e[1])); err != nil {
			t.Error(err)
		}
	}
}

func TestAStateOfTheFirstVersionIsStillRead(t *testing.T) {
	const state = `{"version":1,"position":1,"read_at":"2026-12-19T10:00:00Z","workers":[],"leases":[],
		"items":[{"repo":"o/r","number":1,"user":"u","step":"new","sessions_used":0,"flow":{"name":"default","version":1}}],
		"waiting_jobs":[{"job":"job-1","repo":"o/r","number":1,"user":"u","role":"implement","since":"2026-12-19T10:00:00Z"}]}`
	if err := ValidateReadState([]byte(state)); err != nil {
		t.Error(err)
	}
}

func TestAReleaseOfTheStateAndAnEventOfOneAreValid(t *testing.T) {
	const state = `{"version":1,"position":0,"read_at":"2026-12-19T10:00:00Z","workers":[],"items":[],"waiting_jobs":[],"leases":[],
		"releases":[{"repo":"o/r","number":1,"user":"u","step":"building","open":true,"items":[]}]}`
	if err := ValidateReadState([]byte(state)); err != nil {
		t.Error(err)
	}
	if err := ValidateReadState([]byte(strings.Replace(state, `"items":[]}]`, `"items":[],"token":"x"}]`, 1))); err == nil {
		t.Error("a release with another field is taken")
	}
	with := strings.Replace(state, `"items":[]}]`, `"items":[],"commands":["approve","continue","stop"],"ended_at":"2026-12-19T10:00:00Z","released_version":"v1.0.0"}]`, 1)
	if err := ValidateReadState([]byte(with)); err != nil {
		t.Error(err)
	}
	if err := ValidateReadState([]byte(strings.Replace(with, `"approve"`, `"merge"`, 1))); err == nil {
		t.Error("a command that is none is taken")
	}
	const event = `{"version":1,"position":1,"time":"2026-12-19T10:00:00Z","type":"t","item":null,"release":{"repo":"o/r","number":1},"data":{}}`
	if err := ValidateReadEvent([]byte(event)); err != nil {
		t.Error(err)
	}
}

func TestTheDocumentedFindingsAreValid(t *testing.T) {
	found := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindAllStringSubmatch(readSide(t), -1)
	if len(found) != 4 {
		t.Fatal("no example of the findings or of the events of an item")
	}
	example := found[1][1]
	if err := ValidateReadFindings([]byte(example)); err != nil {
		t.Error(err)
	}
	if !strings.Contains(example, `"evidence"`) || !strings.Contains(example, `"notes"`) {
		t.Error("the example of the findings names no evidence or no notes")
	}
	for name, body := range map[string]string{
		"an unknown field of evidence": strings.Replace(example, `"criterion"`, `"code": "x", "criterion"`, 1),
		"evidence without met":         strings.Replace(example, `"met": false, `, ``, 1),
		"evidence without a criterion": strings.Replace(example, `"criterion": "1 the total counts the discount", `, ``, 1),
	} {
		if body == example {
			t.Fatalf("%s changes nothing", name)
		}
		if err := ValidateReadFindings([]byte(body)); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
	if err := ValidateReadItemEvents([]byte(found[2][1])); err != nil {
		t.Error(err)
	}
}

func TestTheDocumentedTotalsAreValid(t *testing.T) {
	found := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindAllStringSubmatch(readSide(t), -1)
	if len(found) != 4 {
		t.Fatal("no example of the totals")
	}
	if err := ValidateReadTotals([]byte(found[3][1])); err != nil {
		t.Error(err)
	}
}

func TestTheDocumentedTrendsAreValid(t *testing.T) {
	doc, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindStringSubmatch(string(doc))
	if found == nil {
		t.Fatal("no example of the trends")
	}
	example := found[1]
	if err := ValidateReadTrends([]byte(example)); err != nil {
		t.Error(err)
	}
	for name, body := range map[string]string{
		"a figure that is missing":  strings.Replace(example, `"handovers": 1,`, ``, 1),
		"an unknown field of a day": strings.Replace(example, `"day": "2030-03-31",`, `"day": "2030-03-31", "text": "x",`, 1),
		"no date":                   strings.Replace(example, `"day": "2030-03-31"`, `"day": "today"`, 1),
		"slots of no registration":  strings.Replace(example, `"slots_last_registered": 2,`, ``, 1),
	} {
		if body == example {
			t.Fatalf("%s changes nothing", name)
		}
		if err := ValidateReadTrends([]byte(body)); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestTheDocumentedReportIsValid(t *testing.T) {
	doc, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(doc), "\n## Report of a period\n")
	found := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindStringSubmatch(section)
	if found == nil {
		t.Fatal("no example of the report")
	}
	if err := ValidateReadReport([]byte(found[1])); err != nil {
		t.Error(err)
	}
	if err := ValidateReadReport([]byte(strings.Replace(found[1], `"number": 7,`, `"number": 7, "handover_reason": "x",`, 1))); err == nil {
		t.Error("a reason of a handover is taken")
	}
	// The conflicts per merged item are optional, and null without a merged item.
	for _, value := range []string{``, `, "conflicts_per_merged_item": null`} {
		body := strings.Replace(found[1], `,
    "conflicts_per_merged_item": 0`, value, 1)
		if body == found[1] {
			t.Fatal("the example has no conflicts per merged item")
		}
		if err := ValidateReadReport([]byte(body)); err != nil {
			t.Errorf("%q: %v", value, err)
		}
	}
}

func TestTheDocumentedSettingFiguresAreValid(t *testing.T) {
	doc, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(doc), "\n## Figures by a setting\n")
	found := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindStringSubmatch(section)
	if found == nil {
		t.Fatal("no example of the figures by a setting")
	}
	if err := ValidateReadSettingFigures([]byte(found[1])); err != nil {
		t.Error(err)
	}
	// A figure that is not known is null and not left out.
	body := strings.Replace(found[1], `"mean_cache_write_tokens": null,`, "", 1)
	if err := ValidateReadSettingFigures([]byte(body)); err == nil {
		t.Error("a figure that is left out is taken")
	}
}

func TestInvalidReadMessagesAreRefused(t *testing.T) {
	const event = `{"version":1,"position":1,"time":"2026-12-19T10:00:00Z","type":"t","item":null,"data":{}}`
	if err := ValidateReadEvent([]byte(event)); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"another version":                strings.Replace(event, `"version":1`, `"version":2`, 1),
		"no item":                        strings.Replace(event, `"item":null,`, ``, 1),
		"a field of a session's payload": strings.Replace(event, `"data":{}`, `"data":{"text":"x"}`, 1),
		"a nested one":                   strings.Replace(event, `"data":{}`, `"data":{"result":{"findings":[]}}`, 1),
		"an object":                      strings.Replace(event, `"data":{}`, `"data":{"reason":{"path":"x"}}`, 1),
		"position 0":                     strings.Replace(event, `"position":1`, `"position":0`, 1),
	} {
		if err := ValidateReadEvent([]byte(body)); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
	for _, data := range []string{`{"limit":0}`, `{"limit":2}`, `{"removed":true}`} {
		if err := ValidateReadEvent([]byte(strings.Replace(event, `"data":{}`, `"data":`+data, 1))); err != nil {
			t.Errorf("%s: %v", data, err)
		}
	}
	for _, data := range []string{`{"limit":"1"}`, `{"limit":-1}`, `{"limit":1.5}`, `{"removed":"true"}`} {
		if err := ValidateReadEvent([]byte(strings.Replace(event, `"data":{}`, `"data":`+data, 1))); err == nil {
			t.Errorf("%s is taken", data)
		}
	}
	const state = `{"version":1,"position":0,"read_at":"2026-12-19T10:00:00Z","workers":[],"items":[],"waiting_jobs":[],"leases":[]}`
	if err := ValidateReadState([]byte(state)); err != nil {
		t.Fatal(err)
	}
	if err := ValidateReadState([]byte(strings.Replace(state, `,"leases":[]`, ``, 1))); err == nil {
		t.Error("a state without leases is taken")
	}
}

func TestTheDocumentedFlowsAreValid(t *testing.T) {
	doc, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "\n## Flows and routes\n")
	example := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindStringSubmatch(section)
	if !ok || example == nil {
		t.Fatal("no example of the flows")
	}
	if err := ValidateReadFlows([]byte(example[1])); err != nil {
		t.Error(err)
	}
	// A route has no field beside those named, so none for a prompt or a path.
	if err := ValidateReadFlows([]byte(strings.Replace(example[1], `"version": 9}`, `"version": 9, "prompt": "x"}`, 1))); err == nil {
		t.Error("a route with another field is taken")
	}
}

func TestTheDocumentedIntakeIsValid(t *testing.T) {
	doc, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "\n## Intake\n")
	example := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindStringSubmatch(section)
	if !ok || example == nil {
		t.Fatal("no example of the intake")
	}
	if err := ValidateReadIntake([]byte(example[1])); err != nil {
		t.Error(err)
	}
	// An entry has no field beside those named, so none for the text of an issue.
	if err := ValidateReadIntake([]byte(strings.Replace(example[1], `"code": "no_mark"`, `"code": "no_mark", "body": "x"`, 1))); err == nil {
		t.Error("an entry with another field is taken")
	}
	if err := ValidateReadIntake([]byte(strings.Replace(example[1], `"code": "no_mark"`, `"code": "other"`, 1))); err == nil {
		t.Error("another code is taken")
	}
}

func TestTheDocumentedReachableRepositoriesAreValid(t *testing.T) {
	doc, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "\n## Repositories the GitHub App can reach\n")
	example := regexp.MustCompile("(?ms)^```json\n(.*?)^```$").FindStringSubmatch(section)
	if !ok || example == nil {
		t.Fatal("no example of the repositories")
	}
	if err := ValidateReachableRepositories([]byte(example[1])); err != nil {
		t.Error(err)
	}
	if err := ValidateReachableRepositories([]byte(strings.Replace(example[1], `"stored":true`, `"stored":true,"token":"x"`, 1))); err == nil {
		t.Error("a repository with another field is taken")
	}
}

func TestTheDocumentedRepositoryCheckIsValid(t *testing.T) {
	doc, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "\n## Check a repository\n")
	example := regexp.MustCompile("(?ms)^```json\n(.*?)^```$").FindStringSubmatch(section)
	if !ok || example == nil {
		t.Fatal("no example of a check")
	}
	if err := ValidateRepositoryCheck([]byte(example[1])); err != nil {
		t.Error(err)
	}
	if err := ValidateRepositoryCheck([]byte(strings.Replace(example[1], `"state":"yes"`, `"state":"maybe"`, 1))); err == nil {
		t.Error("another state is taken")
	}
}

func TestTheDocumentedOpenIssuesAreValid(t *testing.T) {
	doc, err := os.ReadFile("../../docs/read.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "\n## Open issues\n")
	section, _, _ = strings.Cut(section, "\n## ")
	examples := regexp.MustCompile("(?ms)^```js\n(.*?)^```$").FindAllStringSubmatch(section, -1)
	if !ok || len(examples) != 2 {
		t.Fatal("no two examples of the open issues")
	}
	for i, validate := range []func([]byte) error{ValidateReadOpenIssues, ValidateReadOpenIssue} {
		example := examples[i][1]
		if err := validate([]byte(example)); err != nil {
			t.Error(err)
		}
		if err := validate([]byte(strings.Replace(example, `"title":`, `"user": "x", "title":`, 1))); err == nil {
			t.Error("another field is taken")
		}
	}
	// An entry of the list has no text of an issue.
	if err := ValidateReadOpenIssues([]byte(strings.Replace(examples[0][1], `"refine": false`, `"refine": false, "body": "x"`, 1))); err == nil {
		t.Error("an entry with a body is taken")
	}
}
