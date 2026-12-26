package deploy

const intakeData = `document.querySelectorAll('app-intake-page [data-repo]').length === 2 && document.querySelector('app-intake-page .command') !== null`

const openIssuesData = `document.querySelector('app-open-issues [data-open]') !== null`

// The dialog is opened as soon as its button is there, once.
const handoverData = `(document.querySelector('[role="dialog"]') ? document.querySelector('[role="dialog"] pre') !== null : (document.querySelector('app-open-issues button.hand-over')?.click(), false))`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"intake", "/intake", intakeData},
			{"intake-open", "/intake?repo=acme%2Fshop", openIssuesData},
			{"intake-handover", "/intake?repo=acme%2Fshop", handoverData},
		},
		check: func(d demoBrowser) {
			d.open("/intake", "the intake", `document.querySelectorAll('app-intake-page [data-repo]').length === 2
				&& document.querySelectorAll('app-intake-page [data-issue]').length === 4
				&& document.querySelectorAll('app-intake-page .command').length === 2`)
		},
	})
}
