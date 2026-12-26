package deploy

// The sections of the report and the charts are read apart.
const dashboardData = `document.querySelectorAll('app-dashboard-page hx-stat-card').length > 3 && document.querySelectorAll('app-dashboard-page app-figure-section').length === 3 && document.querySelector('app-dashboard-page app-release-section li') !== null && document.querySelector('app-dashboard-page app-trend-chart canvas') !== null`

func init() {
	addPage(demoPage{
		pictures: []pagePicture{
			{"dashboard", "/dashboard", dashboardData},
		},
	})
}
