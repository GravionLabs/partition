package protocol

import (
	"strings"
	"testing"
)

const repositoryValue = `{"on":false,"base":"main","user":"a","accept_label":null,"skip_labels":null,` +
	`"close_issues":false,"flaky_issues":false,"red_base_issues":false,"plan_issues":false,"plan_label":null,` +
	`"proposals":false,"release":{"candidate_workflow":"","release_workflow":"r.yml","test":null,"test_needs":null}}`

func repositoryChange(repo, value string) string {
	return `{"name":"repository","repo":"` + repo + `","revision":0,"value":` + value + `}`
}

func TestASettingChangeIsReadStrictly(t *testing.T) {
	for name, body := range map[string]string{
		"cost limit": `{"name":"daily_cost_limit","revision":0,"value":{"usd":10}}`,
		"removal":    `{"name":"daily_cost_limit","revision":3,"value":null}`,
		"schedule": `{"name":"schedule","user":"a","worker":"b","revision":1,"value":` +
			`{"time_zone":"UTC","schedule":[{"days":["mon"],"from":"00:00","to":"24:00","slots":0}]}}`,
		"repository": repositoryChange("o/r", repositoryValue),
		"with dependency issues": repositoryChange("o/r", strings.Replace(repositoryValue, `"on":false`,
			`"on":false,"dependency_issues":true`, 1)),
		"with a rhythm": repositoryChange("o/r", strings.Replace(repositoryValue, `"on":false`,
			`"on":false,"rhythms":{"project-review":{"every_weeks":4,"at":"02:00","time_zone":"UTC"}}`, 1)),
		"rhythms in days": repositoryChange("o/r", strings.Replace(repositoryValue, `"on":false`,
			`"on":false,"rhythms":{"observe":{"every_days":1,"at":"02:00","time_zone":"UTC"},"learn":{"every_weeks":2,"at":"03:00","time_zone":"UTC"}}`, 1)),
		"rhythms removed": repositoryChange("o/r", strings.Replace(repositoryValue, `"on":false`,
			`"on":false,"rhythms":null`, 1)),
		"accept label": `{"name":"accept_label","revision":0,"value":"go"}`,
		"skip labels":  `{"name":"skip_labels","revision":0,"value":[]}`,
		"default":      `{"name":"skip_labels","revision":2,"value":null}`,
		"with a sandbox mark": repositoryChange("o/r", strings.Replace(repositoryValue, `"on":false`,
			`"on":false,"sandbox":true`, 1)),
		"with issues from breakdowns": repositoryChange("o/r", strings.Replace(repositoryValue, `"on":false`,
			`"on":false,"breakdown_issues":true`, 1)),
		"without issues from breakdowns": repositoryChange("o/r", strings.Replace(repositoryValue, `"on":false`,
			`"on":false,"breakdown_issues":false`, 1)),
		"repository out": repositoryChange("o/r", `null`),
	} {
		if _, err := DecodeSettingChange([]byte(body)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, body := range map[string]string{
		"unknown field":           `{"name":"daily_cost_limit","revision":0,"value":null,"by":"a"}`,
		"other setting":           `{"name":"web","revision":0,"value":null}`,
		"no revision":             `{"name":"daily_cost_limit","value":null}`,
		"negative revision":       `{"name":"daily_cost_limit","revision":-1,"value":null}`,
		"limit of a worker":       `{"name":"daily_cost_limit","user":"a","worker":"b","revision":0,"value":null}`,
		"schedule of nobody":      `{"name":"schedule","revision":0,"value":null}`,
		"control character":       `{"name":"schedule","user":"a\u0000","worker":"b","revision":0,"value":null}`,
		"a limit as schedule":     `{"name":"schedule","user":"a","worker":"b","revision":0,"value":{"usd":1}}`,
		"repository without name": `{"name":"repository","revision":0,"value":` + repositoryValue + `}`,
		"not a repository":        repositoryChange("o", repositoryValue),
		"name beyond ASCII":       repositoryChange("o\u017f/r", repositoryValue),
		"part of a repository":    repositoryChange("o/r", `{"on":false}`),
		"faults":                  repositoryChange("o/r", strings.Replace(repositoryValue, `"test":null`, `"faults":"propose","test":null`, 1)),
		"key of the file":         repositoryChange("o/r", strings.Replace(repositoryValue, `"on"`, `"routes":[],"on"`, 1)),
		"section of the file":     `{"name":"flows","revision":0,"value":null}`,
		"rhythm of another kind": repositoryChange("o/r", strings.Replace(repositoryValue, `"on":false`,
			`"on":false,"rhythms":{"acceptance":{"every_weeks":4,"at":"02:00","time_zone":"UTC"}}`, 1)),
		"label of a repository": `{"name":"accept_label","repo":"o/r","revision":0,"value":"go"}`,
		"one label as a list":   `{"name":"accept_label","revision":0,"value":["go"]}`,
	} {
		if _, err := DecodeSettingChange([]byte(body)); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestTheSettingOfARepositorySaysWhenRefineRunsStart(t *testing.T) {
	for keys, valid := range map[string]bool{
		`"refine_at":"07:00 Europe/Berlin","refine_on_label":true`: true,
		`"refine_at":null`:                         true,
		`"refine_at":"07:00"`:                      false,
		`"refine_at":"24:00 UTC"`:                  false,
		`"refine_on_label":"yes"`:                  false,
		`"refine_write":false,"refine_split":null`: true,
		`"refine_write":"off"`:                     false,
		`"refine_split":1`:                         false,
		`"refine_at":"07:00 Etc/GMT+1"`:            true,
	} {
		value := strings.TrimSuffix(repositoryValue, "}") + "," + keys + "}"
		body := `{"version":1,"settings":[{"name":"repository","repo":"o/r","revision":2,"value":` + value + `}]}`
		if err := ValidateSettings([]byte(body)); (err == nil) != valid {
			t.Errorf("%s: %v", keys, err)
		}
	}
}

func TestTheAnswersAboutSettingsHaveASchema(t *testing.T) {
	held := `{"name":"daily_cost_limit","revision":4,"value":{"usd":1,"time_zone":"UTC"},"by":"a","at":"2026-12-23T10:00:00Z"}`
	never := `{"name":"schedule","user":"a","worker":"b","revision":0,"value":null}`
	repository := `{"name":"repository","repo":"o/r","revision":2,"value":` + repositoryValue + `}`
	labels := `{"name":"skip_labels","revision":3,"value":["x"]}`
	for name, err := range map[string]error{
		"repository": ValidateSettings([]byte(`{"version":1,"settings":[` + repository + `,` + labels + `]}`)),
		"settings":   ValidateSettings([]byte(`{"version":1,"settings":[` + held + `,` + never + `]}`)),
		"response":   ValidateSettingChangeResponse([]byte(`{"version":1,"setting":` + held + `}`)),
		"conflict":   ValidateSettingConflict([]byte(`{"error":"changed_since","version":1,"setting":` + never + `}`)),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := ValidateSettings([]byte(`{"version":1,"settings":[{"name":"daily_cost_limit","revision":1,"value":5}]}`)); err == nil {
		t.Error("a value of another shape is taken")
	}
}
