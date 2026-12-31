package deploy

// The lines of the repositories are there once the activity is read.
const activityData = `document.querySelectorAll('app-activity-page [role="gridcell"]').length > 0`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"activity", "/activity", activityData},
		},
		check: func(d demoBrowser) {
			d.open("/activity", "the activity by repository", activityData)
		},
	})
}
