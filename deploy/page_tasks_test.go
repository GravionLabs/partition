package deploy

const tasksData = `document.querySelectorAll('app-tasks-page li[data-task]').length >= 3`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"tasks", "/tasks", tasksData},
		},
		check: func(d demoBrowser) {
			d.open("/tasks", "the tasks", `document.querySelectorAll('app-tasks-page li[data-task]').length === 3`)
		},
	})
}
