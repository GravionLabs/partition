package deploy

const flowListData = `document.querySelectorAll('app-flows-page li[data-flow]').length > 0`

// The diagram is drawn and a route is named once the flows are read.
const flowsData = `document.querySelector('app-flow-page hx-flow [data-node-id]') !== null && document.querySelector('app-flow-page .route') !== null`

// The properties of a step, in the panel.
const flowStepData = `document.querySelector('app-flow-page hx-flow [data-node-id]') !== null && document.querySelector('app-flow-page [data-part="step"]') !== null`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"flow-list", "/flows", flowListData},
			{"flows", "/flows/default", flowsData},
			{"flow-step", "/flows/default?step=review", flowStepData},
		},
	})
}
