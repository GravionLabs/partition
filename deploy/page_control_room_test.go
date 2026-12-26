package deploy

import (
	"fmt"
	"time"
)

const roomData = `document.querySelectorAll('app-rows li > a:not(.poimen)').length > 0 && document.querySelector('app-today dl') !== null`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"control-room", "/", roomData},
			{"control-room-empty", "/?empty=1", emptyData},
		},
		check: func(d demoBrowser) {
			// The control room: what needs a person, runs and waits, workers, figures.
			d.visit("/", "the control room", `document.querySelectorAll('app-rows li > a:not(.poimen)').length === 13`)
			rows := func(section string, n int) {
				d.b.Expect(section, fmt.Sprintf(`document.querySelectorAll('section[aria-labelledby="%s"] app-rows li > a:not(.poimen)').length === %d`, section, n))
			}
			rows("needs", 5)
			rows("running", 3)
			rows("waiting", 5)
			d.b.Expect("blocked issues", `document.querySelector('#waiting-list').textContent.replace(/\s+/g, ' ').includes('Waits for #111.')`)
			d.b.Expect("workers that are not silent", `document.querySelectorAll('app-workers li').length === 2
				&& document.querySelector('app-workers .silent') === null`)
			d.b.Until("the figures of today", `(() => {
				const figures = Object.fromEntries([...document.querySelectorAll('app-today > dl > dt')]
					.map((n) => [n.textContent.trim(), n.nextElementSibling.textContent.trim()]));
				return figures['Merged'] === '4' && figures['Merged by hand'] === '1' && figures['Handed over'] === '3' && ['Accepted to merged', 'Waited for start', 'Start to merged']
					.every((name) => name in figures && figures[name] !== 'missing');
			})()`, 30*time.Second)
			d.keep("/")
		},
	})
}
