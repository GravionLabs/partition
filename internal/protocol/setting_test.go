package protocol

import "testing"

func TestASettingChangeIsReadStrictly(t *testing.T) {
	for name, body := range map[string]string{
		"cost limit": `{"name":"daily_cost_limit","revision":0,"value":{"usd":10}}`,
		"removal":    `{"name":"daily_cost_limit","revision":3,"value":null}`,
		"schedule": `{"name":"schedule","user":"a","worker":"b","revision":1,"value":` +
			`{"time_zone":"UTC","schedule":[{"days":["mon"],"from":"00:00","to":"24:00","slots":0}]}}`,
	} {
		if _, err := DecodeSettingChange([]byte(body)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, body := range map[string]string{
		"unknown field":       `{"name":"daily_cost_limit","revision":0,"value":null,"by":"a"}`,
		"other setting":       `{"name":"web","revision":0,"value":null}`,
		"no revision":         `{"name":"daily_cost_limit","value":null}`,
		"negative revision":   `{"name":"daily_cost_limit","revision":-1,"value":null}`,
		"limit of a worker":   `{"name":"daily_cost_limit","user":"a","worker":"b","revision":0,"value":null}`,
		"schedule of nobody":  `{"name":"schedule","revision":0,"value":null}`,
		"control character":   `{"name":"schedule","user":"a\u0000","worker":"b","revision":0,"value":null}`,
		"a limit as schedule": `{"name":"schedule","user":"a","worker":"b","revision":0,"value":{"usd":1}}`,
	} {
		if _, err := DecodeSettingChange([]byte(body)); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestTheAnswersAboutSettingsHaveASchema(t *testing.T) {
	held := `{"name":"daily_cost_limit","revision":4,"value":{"usd":1,"time_zone":"UTC"},"by":"a","at":"2026-12-23T10:00:00Z"}`
	never := `{"name":"schedule","user":"a","worker":"b","revision":0,"value":null}`
	for name, err := range map[string]error{
		"settings": ValidateSettings([]byte(`{"version":1,"settings":[` + held + `,` + never + `]}`)),
		"response": ValidateSettingChangeResponse([]byte(`{"version":1,"setting":` + held + `}`)),
		"conflict": ValidateSettingConflict([]byte(`{"error":"changed_since","version":1,"setting":` + never + `}`)),
	} {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := ValidateSettings([]byte(`{"version":1,"settings":[{"name":"daily_cost_limit","revision":1,"value":5}]}`)); err == nil {
		t.Error("a value of another shape is taken")
	}
}
