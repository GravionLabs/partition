package deploy

const intakeData = `document.querySelectorAll('app-intake-page [data-repo]').length === 2 && document.querySelector('app-intake-page .command') !== null`

const openIssuesData = `document.querySelector('app-open-issues [data-open]') !== null`

// The dialog is opened as soon as its button is there, once.
const handoverData = `(document.querySelector('[role="dialog"]') ? document.querySelector('[role="dialog"] pre') !== null : (document.querySelector('app-open-issues button.hand-over')?.click(), false))`

// All shown issues are selected, then their dialog is opened.
const severalData = `(document.querySelector('[role="dialog"]') ? document.querySelectorAll('[role="dialog"] pre[aria-label^="Text of"]').length === 3 : (document.querySelector('app-open-issues button.hand-selected')?.click() ?? document.querySelector('app-open-issues input[name="all-shown"]:not(:checked)')?.click(), false))`

// The dialog of the issue that a refinement wrote shows what it changed.
const refinedData = `(document.querySelector('[role="dialog"]')
	? document.querySelector('[role="dialog"] app-refinement-changes')?.textContent.includes('-Customers want a receipt.') === true
	: (document.querySelector('app-open-issues [data-open="121"] .refined') && document.querySelector('[data-open="121"] button.hand-over').click(), false))`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"intake", "/intake", intakeData},
			{"intake-open", "/intake?repo=acme%2Fshop", openIssuesData},
			{"intake-handover", "/intake?repo=acme%2Fshop", handoverData},
			{"intake-several", "/intake?repo=acme%2Fshop", severalData},
		},
		check: func(d demoBrowser) {
			d.open("/intake", "the intake", `document.querySelectorAll('app-intake-page [data-repo]').length === 2
				&& document.querySelectorAll('app-intake-page [data-issue]').length === 5
				&& document.querySelectorAll('app-intake-page .command').length === 2`)
			d.open("/intake?repo=acme%2Fshop", "the changes of a refined issue", refinedData)
		},
	})
}
