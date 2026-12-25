package browsertest

import (
	"net/url"
	"testing"
	"time"
)

// A page that breaks a serious or critical rule is found, one that does not is
// not, and a rule that is off is not run.
func TestAccessibilityFindsSeriousAndCriticalRules(t *testing.T) {
	axe := Axe(t, "../../web")
	b := Start(t, Chrome(t))
	check := func(body string, off []Exception) map[string]string {
		t.Helper()
		b.Call("Page.navigate", map[string]any{"url": "data:text/html," + url.PathEscape(
			`<!doctype html><html lang="en"><title>page</title><body><main><h1>Page</h1>`+body+`</main>`)})
		b.Until("the page", `document.readyState === 'complete' && document.querySelector('h1') !== null`, time.Minute)
		found := map[string]string{}
		for _, f := range b.Accessibility(axe, off) {
			found[f.Rule] = f.Impact
		}
		return found
	}
	broken := `<img src="data:,"><p style="color:#bbb;background:#fff">faint</p>`
	if got := check(broken, nil); got["image-alt"] != "critical" || got["color-contrast"] != "serious" {
		t.Errorf("a broken page: %v", got)
	}
	if got := check(broken, []Exception{{Rule: "image-alt", Reason: "a test"}}); got["image-alt"] != "" || got["color-contrast"] == "" {
		t.Errorf("with a rule off: %v", got)
	}
	two := `<img src="data:,"><img class="known" src="data:,">`
	except := []Exception{{Rule: "image-alt", Selector: ".known", Reason: "a test"}}
	if got := check(two, except); got["image-alt"] != "critical" {
		t.Errorf("an element beside an excepted one: %v", got)
	}
	if got := check(`<img class="known" src="data:,">`, except); len(got) != 0 {
		t.Errorf("an excepted element: %v", got)
	}
	if got := check(`<img src="data:," alt="nothing"><p>plain</p>`, nil); len(got) != 0 {
		t.Errorf("a page without a fault: %v", got)
	}
}
