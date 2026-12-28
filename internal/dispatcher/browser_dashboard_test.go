package dispatcher_test

import (
	"testing"
	"time"
)

// On a wide screen all figures up to Disturbances are seen without scrolling,
// with the switch Details off, as it is at first; Space turns it.
func TestTheFiguresOfTheDashboardFitAWideWindow(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 1920, "height": 1080, "deviceScaleFactor": 1, "mobile": false,
	})
	b.open(demoPage{path: "/dashboard", ready: dashboardReady}, "light")
	b.Screenshot("dashboard-1920.png")
	bottom := `(() => {
		const section = [...document.querySelectorAll('app-dashboard-page app-figure-section')]
			.find((s) => s.querySelector('h2').textContent.trim() === 'Disturbances');
		return Math.ceil(section.querySelector('.cards').getBoundingClientRect().bottom);
	})()`
	got, err := b.Evaluate(bottom)
	if err != nil {
		t.Fatal(err)
	}
	if y, _ := got.(float64); y <= 0 || y > 1080 {
		t.Errorf("the section Disturbances ends at %v px of a window of 1080 px", got)
	}

	b.Eval(`document.querySelector('app-dashboard-page input[name="details"]').focus()`)
	b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": " ", "code": "Space", "windowsVirtualKeyCode": 32, "text": " "})
	b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": " ", "code": "Space", "windowsVirtualKeyCode": 32})
	b.Until("the details", `document.querySelector('app-dashboard-page input[name="details"]').checked
		&& document.querySelector('app-dashboard-page .counts') !== null`, 5*time.Second)
	b.Screenshot("dashboard-1920-details.png")
}
