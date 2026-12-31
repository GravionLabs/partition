package deploy

const itemData = `document.querySelectorAll('app-item [data-entry]').length > 3`

// The page opens with the diagram. A narrow page has none: the app draws it
// from 48rem on.
const flowData = `(!matchMedia('(min-width: 48rem)').matches || document.querySelector('app-item hx-flow [data-node-id="handover"]') !== null)`

// The timeline of a wide page is behind a tab, which is opened as soon as it is
// there.
const timelineData = `(!matchMedia('(min-width: 48rem)').matches || document.querySelector('app-item [role="tab"][aria-selected="true"]')?.textContent.trim() === 'Timeline' || (document.querySelector('app-item [role="tab"][aria-selected="false"]')?.click(), false))`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"item-handed-over", "/items/acme/field-service-mobile-app/44", itemData + ` && document.querySelector('app-item .needs') !== null && ` + timelineData},
			{"item-flow", "/items/acme/field-service-mobile-app/44", itemData + " && " + flowData},
			{"item-merged-by-person", "/items/acme/shop/103",
				itemData + ` && document.querySelector('app-item').textContent.includes('A person merged it after the handover.') && ` + timelineData},
		},
		check: func(d demoBrowser) {
			d.open("/items/acme/shop/103", "an item a person merged",
				`document.querySelector('app-item').textContent.includes('A person merged it after the handover.')`)
			d.open("/items/acme/field-service-mobile-app/41", "the page of an item", `document.querySelectorAll('app-item [data-entry]').length > 3`)
		},
	})
}
