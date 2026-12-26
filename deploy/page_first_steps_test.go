package deploy

// The marks are done once the person and the settings are read.
const emptyData = `document.querySelectorAll('app-checklist li').length === 6 && document.querySelector('app-checklist [data-mark="reading"]') === null`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"first-steps", "/first-steps", emptyData},
		},
	})
}
