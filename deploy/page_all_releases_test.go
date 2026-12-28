package deploy

// The demo has four ended releases; with the report of the period they are there.
const allReleasesData = `document.querySelectorAll('app-all-releases-page [data-release]').length >= 4`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"all-releases", "/releases/all", allReleasesData},
		},
		check: func(d demoBrowser) {
			d.open("/releases/all", "all releases", allReleasesData+`
				&& document.querySelector('app-all-releases-page').textContent.includes('No version')`)
		},
	})
}
