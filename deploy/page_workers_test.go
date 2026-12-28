package deploy

// The link to the settings comes with the answer of who is signed in.
const workersData = `document.querySelectorAll('app-workers-page li a.settings').length > 0`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"workers", "/workers", workersData},
		},
		check: func(d demoBrowser) {
			d.open("/workers", "the workers", `document.querySelectorAll('app-workers-page .cards > li').length === 2
				&& document.querySelectorAll('app-workers-page .worktrees li').length === 2
				&& document.querySelectorAll('app-workers-page .worktrees hx-tag').length === 1
				&& document.querySelector('app-workers-page .worktrees').textContent.includes('Safe to remove: merged')
				&& document.querySelectorAll('app-workers-page .cards > li hx-tag').length === 3
				&& document.querySelector('app-update-panel .line').textContent.includes('It is the turn of demo/comet')
				&& document.querySelector('app-update-panel .before').textContent.includes('It stopped at demo/comet')`)
		},
	})
}
