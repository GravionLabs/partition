package deploy

import (
	"fmt"
	"time"
)

const roomData = `document.querySelectorAll('app-rows li > a:not(.poimen)').length > 0 && document.querySelector('app-today dl') !== null && document.querySelector('app-activity-grid .frame:not(.reading)') !== null`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"control-room", "/", roomData},
			{"control-room-empty", "/?empty=1", emptyData},
		},
		check: func(d demoBrowser) {
			// The control room: what needs a person, runs, is next and blocked, workers, figures.
			d.visit("/", "the control room", `document.querySelectorAll('app-rows li > a:not(.poimen)').length === 17`)
			rows := func(section string, n int) {
				d.b.Expect(section, fmt.Sprintf(`document.querySelectorAll('section[aria-labelledby="%s"] app-rows li > a:not(.poimen)').length === %d`, section, n))
			}
			rows("needs", 5)
			rows("running", 3)
			rows("next", 3)
			// Three blocked issues below three blockers, one of them in a chain.
			rows("blocked", 6)
			d.b.Expect("a chain of blockers", `[...document.querySelectorAll('#blocked-list li')]
				.map((li) => li.getAttribute('aria-level')).includes('3')
				&& document.querySelector('#blocked-list').textContent.replace(/\s+/g, ' ').includes('Waits for #115.')`)
			d.b.Expect("the chain is indented", `(() => {
				const left = [...document.querySelectorAll('#blocked-list li .number')].slice(0, 3)
					.map((n) => n.getBoundingClientRect().left);
				return left[1] > left[0] && left[2] > left[1];
			})()`)
			d.b.Expect("workers that are not silent", `document.querySelectorAll('app-workers li').length === 2
				&& document.querySelector('app-workers .silent') === null`)
			d.b.Until("the figures of today", `(() => {
				const figures = Object.fromEntries([...document.querySelectorAll('app-today > dl > dt')]
					.map((n) => [n.textContent.trim(), n.nextElementSibling.textContent.trim()]));
				return figures['Merged'] === '4' && figures['Merged by hand'] === '1' && figures['Handed over'] === '3' && ['Lead time', 'Wait time', 'Delivery time']
					.every((name) => name in figures && figures[name] !== 'missing');
			})()`, 30*time.Second)
			d.keep("/")
		},
	})
}
