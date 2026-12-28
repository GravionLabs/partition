package dispatcher_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/store"
)

// The page offers the update of partition or shows the command, follows one
// that fails and says why. It and the dialog pass the accessibility check, wide
// and at 400 px.
func TestTheUpdateOfPartitionInABrowser(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	ctx := context.Background()
	const (
		panel  = `document.querySelector('app-partition-update')`
		button = `document.querySelector('app-partition-update button.start')`
		dialog = `document.querySelector('[role="dialog"]')`
	)
	page := demoPage{path: "/workers", ready: panel + ` !== null`}
	with := func(allowed bool) func(*dispatcher.Options) {
		return func(o *dispatcher.Options) {
			o.SelfUpdate = &dispatcher.SelfUpdate{
				Allowed: allowed,
				Command: func(v string) string {
					return "partition update --version " + v + " --workers --restart dispatcher.pid"
				},
				Running:    func() (bool, error) { return true, nil },
				Exchanging: func() bool { return false },
				Start:      func(context.Context, string, int64) error { return nil },
			}
		}
	}
	// each looks at the page in both themes and widths.
	each := func(b *demoBrowser, name string, look func()) {
		t.Helper()
		for _, theme := range []string{"light", "dark"} {
			b.media(theme, "reduce")
			for _, width := range []int{1280, 400} {
				b.viewport(width)
				b.open(page, theme)
				look()
				at := fmt.Sprintf("%s-%d-%s", name, width, theme)
				b.Expect(at+": nothing sideways", `document.documentElement.scrollWidth <= innerWidth
					&& [...document.querySelectorAll('app-partition-update *, [role="dialog"] *')].every((n) => n.getBoundingClientRect().right <= innerWidth + 0.5)`)
				for _, f := range b.Accessibility(axe, axeOff) {
					text, _ := json.MarshalIndent(f, "", "  ")
					t.Errorf("%s: %s", at, text)
				}
				b.Screenshot("partition-" + at + ".png")
			}
		}
	}

	off := newDemoBrowser(t, with(false))
	each(off, "off", func() {
		off.Until("the command", panel+`.querySelector('.command code')?.textContent.includes('partition update --version') === true && `+button+` === null`, 10*time.Second)
	})

	b := newDemoBrowser(t, with(true))
	each(b, "dialog", func() {
		b.Until("the button", button+` !== null`, 10*time.Second)
		b.Eval(button + `.click()`)
		b.Until("the dialog", dialog+`?.textContent.includes('Running sessions go on') === true`, 5*time.Second)
	})
	b.open(page, "dark")
	u, _, err := b.store.StartPartitionUpdate(ctx, "9.9.9", demo.Version, demo.User, store.ViaWeb)
	if err != nil {
		t.Fatal(err)
	}
	b.Until("the page follows the start", panel+`.querySelector('.goes-on').textContent.includes('is checked and installed') && `+button+` === null`, 10*time.Second)
	if _, err := b.store.EndPartitionUpdate(ctx, u.ID, "partition 9.9.9 did not come up"); err != nil {
		t.Fatal(err)
	}
	each(b, "failed", func() {
		b.Until("why it failed", panel+`.querySelector('.reason')?.textContent.includes('partition 9.9.9 did not come up') === true`, 10*time.Second)
	})
}
