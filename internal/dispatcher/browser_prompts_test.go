package dispatcher_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
)

// The prompts of the settings: beside the list in a wide window, in its place at
// 400 px, with nothing that scrolls sideways (docs/STYLEGUIDE.md, "A page at
// 400 px"). The styles of the editor and of the difference, which CodeMirror
// makes at run time, are allowed by the security policy: only a browser shows it.
func TestThePromptsFitANarrowPage(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	b := newDemoBrowser(t)
	b.WatchPolicy()
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		for _, width := range []int{1280, 400} {
			b.viewport(width)
			p := &promptsPage{demoBrowser: b, axe: axe, at: fmt.Sprintf(" at %d px, %s", width, theme), name: fmt.Sprintf("%d-%s.png", width, theme)}
			if width == 400 {
				p.openNarrow(theme)
			} else {
				p.openWide(theme)
			}
			p.checkEditor()
			p.versions(width == 400)
			p.question()
			p.onlyMarkdown()
			b.NoPolicyViolation()
		}
	}
}

// promptsPage is the page of the prompts in one theme and width.
type promptsPage struct {
	*demoBrowser
	axe, at, name string
}

func (p *promptsPage) checkView(view string) {
	p.t.Helper()
	p.Screenshot("settings-prompts-" + view + "-" + p.name)
	p.Expect(view+": nothing scrolls sideways"+p.at, `document.documentElement.scrollWidth <= innerWidth
		&& [...document.querySelectorAll('app-prompts, app-prompts *, .hx-dialog *')].every((n) =>
			n.closest('.cm-announced') || n.scrollWidth <= n.clientWidth + 1 || !['auto', 'scroll'].includes(getComputedStyle(n).overflowX))`)
	for _, f := range p.Accessibility(p.axe, axeOff) {
		text, _ := json.MarshalIndent(f, "", "  ")
		p.t.Errorf("%s%s: %s", view, p.at, text)
	}
}

func (p *promptsPage) openWide(theme string) {
	p.t.Helper()
	// The address of the page alone goes on to the first prompt.
	p.open(demoPage{path: "/settings/cost-limit", ready: `document.querySelector('app-cost-limit-form') !== null`}, theme)
	if loaded := p.loaded(editorCode); loaded != false {
		p.t.Errorf("the editor is loaded with another page%s: %v", p.at, loaded)
	}
	p.Eval(`[...document.querySelectorAll('.hx-tree-node-label')].find((n) => n.textContent.trim() === 'Prompts').click()`)
	p.Until("the first prompt"+p.at, `location.pathname.startsWith('/settings/prompts/')
		&& document.querySelector('app-prompt-list [aria-current="page"]') !== null
		&& document.querySelector('app-prompt-text .cm-content') !== null`, 30*time.Second)
	if loaded := p.loaded(editorCode); loaded != true {
		p.t.Errorf("the code of the editor is not found where it is shown%s: %v", p.at, loaded)
	}
	p.Expect("the list is on the left and scrolls by itself, the prompt is in sight"+p.at, `(() => {
		const list = document.querySelector('app-prompt-list');
		const box = (s) => document.querySelector(s).getBoundingClientRect();
		const page = document.querySelector('.hx-settings-scroll');
		list.scrollTop = 1e6;
		const scrolled = list.scrollTop > 0 && page.scrollTop === 0;
		list.scrollTop = 0;
		return scrolled && page.scrollHeight <= page.clientHeight + 1
			&& box('app-prompt-list').right <= box('.prompt').left && box('app-prompt-text button[type="submit"]').bottom <= innerHeight;
	})()`)
	p.pick()
}

// What tells the code of a script, also after the build made it small.
const (
	editorCode      = "cm-scroller"
	markdownGrammar = "ATXHeading"
	// Each grammar of CodeMirror but the one of Markdown is a table that starts like this.
	otherGrammar = "version:14,states"
)

// loaded reports whether a script the page loaded so far holds the code.
func (p *promptsPage) loaded(code string) any {
	p.t.Helper()
	loaded, err := p.Await(fmt.Sprintf(`Promise.all(performance.getEntriesByType('resource').map((e) => e.name).filter((name) => name.endsWith('.js'))
		.map((name) => fetch(name).then((r) => r.text()))).then((all) => all.some((text) => text.includes(%q)))`, code))
	if err != nil {
		p.t.Fatal(err)
	}
	return loaded
}

// onlyMarkdown checks that the editor and the difference load no other language.
func (p *promptsPage) onlyMarkdown() {
	p.t.Helper()
	if loaded := p.loaded(markdownGrammar); loaded != true {
		p.t.Errorf("the grammar of Markdown is not found%s: %v", p.at, loaded)
	}
	if loaded := p.loaded(otherGrammar); loaded != false {
		p.t.Errorf("the grammar of another language is loaded%s: %v", p.at, loaded)
	}
}

func (p *promptsPage) openNarrow(theme string) {
	p.t.Helper()
	p.open(demoPage{path: "/settings/prompts", ready: `document.querySelector('app-prompt-list a') !== null`}, theme)
	p.Expect("the list comes first"+p.at, `document.querySelector('app-prompts .prompt') === null`)
	p.checkView("list")
	p.pick()
	p.Expect("the prompt takes the place of the list"+p.at, `document.querySelector('app-prompt-list') === null`)
	p.Eval(`document.querySelector('app-prompts a.back').click()`)
	p.Until("the way back"+p.at, `document.querySelector('app-prompt-list a') !== null && document.querySelector('app-prompts .prompt') === null`, 5*time.Second)
	p.pick()
}

func (p *promptsPage) pick() {
	p.t.Helper()
	p.Eval(fmt.Sprintf(`document.querySelector('[data-prompt=%q]').click()`, demoPrompt))
	p.Until("the picked prompt"+p.at, fmt.Sprintf(`location.pathname === '/settings/prompts/%s' && %s`, demoPrompt, promptReady), 30*time.Second)
}

// checkEditor checks the editor: its styles apply, the placeholders of the prompt are
// marked, and Tab leaves it.
func (p *promptsPage) checkEditor() {
	p.t.Helper()
	p.Until("Markdown is colored"+p.at, `[...document.querySelectorAll('app-prompt-text .cm-line span')].some((n) => getComputedStyle(n).fontWeight === '600' && n.textContent.includes('Push'))`, 10*time.Second)
	p.Expect("only the placeholders are marked"+p.at, `(() => {
		const marks = [...document.querySelectorAll('app-prompt-text .prompt-placeholder')];
		return marks.length > 3 && marks.every((n) => getComputedStyle(n).outlineStyle === 'solid' && n.textContent !== '{this}')
			&& document.querySelector('app-prompt-text .cm-content').textContent.includes('{this}');
	})()`)
	p.numbered("app-prompt-text")
	p.checkView("text")
	p.Eval(`document.querySelector('app-prompt-text .cm-content').focus()`)
	p.Press("Tab", 9)
	p.Expect("Tab leaves the editor"+p.at, `document.activeElement.textContent.trim() === 'Save prompt'`)
}

// numbered checks that the numbers of an editor stand beside their lines.
func (p *promptsPage) numbered(in string) {
	p.t.Helper()
	p.Until("each number stands beside its line in "+in+p.at, fmt.Sprintf(`(() => {
		const tops = (s) => [...document.querySelectorAll(%[1]q + ' ' + s)].map((n) => n.getBoundingClientRect().top);
		// The first is a hidden one that keeps the width.
		const numbers = tops('.cm-lineNumbers .cm-gutterElement').slice(1);
		const lines = tops('.cm-content > .cm-line');
		// The empty line after the last line break has no number.
		if ([...document.querySelectorAll(%[1]q + ' .cm-content > .cm-line')].at(-1)?.textContent === '' && lines.length === numbers.length + 1) lines.pop();
		return numbers.length > 5 && numbers.length === lines.length && numbers.every((top, i) => Math.abs(top - lines[i]) < 2);
	})()`, in), 5*time.Second)
}

func (p *promptsPage) versions(narrow bool) {
	p.t.Helper()
	p.Until("the versions"+p.at, promptVersionsReady, 10*time.Second)
	p.Expect("one column when narrow"+p.at, fmt.Sprintf(`(document.querySelector('app-prompt-versions .cm-mergeView') === null) || !%t`, narrow))
	p.Expect("what changed is colored"+p.at, `[...document.querySelectorAll('app-prompt-versions .cm-changedLine, app-prompt-versions .cm-insertedLine')]
		.some((n) => getComputedStyle(n).backgroundColor !== 'rgba(0, 0, 0, 0)')`)
	p.checkView("versions")
}

// question checks the difference in the dialog before a change.
func (p *promptsPage) question() {
	p.t.Helper()
	p.Eval(`[...document.querySelectorAll('app-prompt-versions button')].find((n) => n.textContent.includes('Bring back')).click()`)
	p.Until("the question"+p.at, `document.querySelector('.hx-dialog app-prompt-diff .cm-content') !== null`, 10*time.Second)
	p.numbered(".hx-dialog")
	p.checkView("question")
}
