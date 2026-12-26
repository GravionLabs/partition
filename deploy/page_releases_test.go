package deploy

// The commands come with the state, the repository without an open release with the settings.
const releasesData = `document.querySelectorAll('app-releases-page [data-repo]').length === 2 && document.querySelector('app-releases-page .command') !== null`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"releases", "/releases", releasesData},
		},
		check: func(d demoBrowser) {
			d.open("/releases", "the releases", `document.querySelectorAll('app-releases-page [data-repo]').length === 2
				&& document.querySelectorAll('app-releases-page .command').length === 2
				&& document.querySelector('app-releases-page').textContent.includes('Waiting for approval')
				&& document.querySelector('app-releases-page').textContent.includes('Open release: none')`)
		},
	})
}
