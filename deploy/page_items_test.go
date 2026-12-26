package deploy

const itemsData = `document.querySelectorAll('app-items-page [data-item]').length > 3`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"items", "/items", itemsData},
		},
	})
}
