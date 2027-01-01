package deploy

const settingsLimitsData = `document.querySelector('app-settings-page app-limits-page form [data-key]') !== null`

// The demo signs in as an operator, who is shown no defaults: the note in their
// place is the page.
const settingsWorkersData = `document.querySelector('app-settings-page app-no-defaults a, app-settings-page app-worker-defaults form') !== null`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"settings", "/settings/repositories", `document.querySelector('app-settings-page app-repository-table [data-repo]') !== null`},
			{"settings-cost-limit", "/settings/cost-limit", `document.querySelector('app-settings-page app-cost-limit-form, app-settings-page hx-field .value li') !== null`},
			{"settings-labels", "/settings/labels", `document.querySelector('app-settings-page app-fixed-labels tbody tr') !== null`},
			{"settings-flows", "/settings/flows", settingsLimitsData},
			{"settings-tasks", "/settings/tasks", settingsLimitsData},
			{"settings-prompts", "/settings/prompts/implement", `document.querySelector('app-prompt-text .prompt-placeholder') !== null`},
			{"settings-workers", "/settings/all-workers", settingsWorkersData},
			{"settings-worker", "/settings/workers/demo/atlas/slots", `document.querySelector('app-worker-page .heartbeat app-ago') !== null && document.querySelector('app-worker-slots') !== null`},
		},
	})
}
