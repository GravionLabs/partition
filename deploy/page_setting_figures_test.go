package deploy

// A value of the setting has a row, and so has a value and a role.
const settingFiguresData = `document.querySelectorAll('app-setting-figures-page tbody tr').length > 1`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			// The address names the period, here the 90 days that cover the clock of the demo.
			{"setting-figures", "/dashboard/setting-figures?setting=repeat_review&start=2025-10-18T00:00:00Z&end=2026-01-16T00:00:00Z", settingFiguresData},
		},
	})
}
