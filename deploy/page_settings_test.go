package deploy

const settingsWorkersData = `document.querySelector('app-settings-page app-worker-table tbody tr') !== null`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"settings", "/settings/repositories", `document.querySelector('app-settings-page app-repository-table [data-repo]') !== null`},
			{"settings-prompts", "/settings/prompts", `document.querySelectorAll('app-prompt-table tbody tr').length > 0`},
			{"settings-workers", "/settings/all-workers", settingsWorkersData},
			{"settings-worker", "/settings/workers/demo/atlas/schedule", `document.querySelector('app-worker-slots .heartbeat app-ago') !== null`},
		},
	})
}
