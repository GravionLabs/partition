package deploy

const boardData = `document.querySelectorAll('app-board a').length > 0`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"board", "/board", boardData},
		},
		check: func(d demoBrowser) {
			d.open("/board", "the board", `document.querySelectorAll('app-board li').length === 8
				&& document.querySelector('app-board').textContent.includes('Merged items: 5')`)
		},
	})
}
