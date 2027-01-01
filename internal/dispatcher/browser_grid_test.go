// The marks of the time grid of the control room (docs/STYLEGUIDE.md, "The time
// grid"), whose colors jsdom does not work out.
package dispatcher_test

import (
	"fmt"
	"testing"
	"time"
)

// gridMarks reads what the marks of the legend and of the columns paint, and
// answers what of it is wrong, "" for nothing.
const gridMarks = `(() => {
	const canvas = document.createElement('canvas');
	canvas.width = canvas.height = 1;
	const paint = canvas.getContext('2d', { willReadFrequently: true });
	const mix = (colors) => {
		for (const color of ['white', ...colors]) {
			paint.fillStyle = color;
			paint.fillRect(0, 0, 1, 1);
		}
		return [...paint.getImageData(0, 0, 1, 1).data].slice(0, 3);
	};
	const luminance = (rgb) => rgb.map((c) => c / 255)
		.map((c) => c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
		.reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i], 0);
	const contrast = (a, b) => {
		const [light, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x);
		return (light + 0.05) / (dark + 0.05);
	};
	const behind = (n) => {
		const found = [];
		for (; n; n = n.parentElement) found.unshift(getComputedStyle(n).backgroundColor);
		return found;
	};
	const wrong = [];
	const dark = document.documentElement.classList.contains('app-dark');
	const legend = document.querySelector('app-activity-grid .legend');
	const lines = [...document.querySelectorAll('app-activity-lines')];
	const heights = {};
	for (const [name, mark] of [['merged', '.bar'], ['red', '.strip.red'], ['person', '.strip.person']]) {
		const shown = legend.querySelector(mark);
		if (!shown) { wrong.push(name + ': not in the legend'); continue; }
		const columns = lines.flatMap((l) => [...l.querySelectorAll('.cell ' + mark)]);
		if (!columns.length) wrong.push(name + ': no column of the demo has it');
		for (const node of [shown, ...columns]) {
			const page = behind(node.parentElement);
			const color = getComputedStyle(node).backgroundColor;
			const got = contrast(mix([...page, color]), mix(page));
			if (got < 3) wrong.push(name + ': contrast ' + got.toFixed(2) + ' to the page');
			if (color !== getComputedStyle(shown).backgroundColor) wrong.push(name + ': another color than in the legend');
		}
		heights[name] = shown.getBoundingClientRect().height;
		for (const node of columns) {
			if (name !== 'merged' && node.getBoundingClientRect().height !== heights[name]) {
				wrong.push(name + ': another height than in the legend');
			}
		}
	}
	if (!(heights.red >= 1.5 * heights.person)) wrong.push('red base and needs a person: heights ' + heights.red + ' and ' + heights.person);
	// The fill of idle time: seen, quieter than every other mark, and merges stand out of it.
	const idle = legend.querySelector('.idle');
	const marked = lines.flatMap((l) => [...l.querySelectorAll('.area.idle')]);
	if (!idle || !marked.length) return [...wrong, 'idle: not drawn'].join('; ');
	const fill = getComputedStyle(idle).backgroundColor;
	const page = behind(idle.parentElement);
	const got = contrast(mix([...page, fill]), mix(page));
	// Quiet on a light page; a dark one would swallow it so.
	if (dark ? got < 4.5 : got < 1.4 || got >= 3) wrong.push('idle: contrast ' + got.toFixed(2) + ' to the page');
	// The light theme keeps its colors and heights. The dark one has the
	// saturated blue and red of Helix (--h-blue-500, --h-red-500), not a muted
	// or pale step, and a red strip higher than the 0.5rem (7 px) of the light one.
	const painted = (mark) => mix([...page, getComputedStyle(legend.querySelector(mark)).backgroundColor]);
	for (const [mark, want] of dark
		? [['.idle', '97,135,197'], ['.strip.red', '199,110,103']]
		: [['.bar', '60,60,67'], ['.idle', '186,213,229'], ['.strip.red', '199,110,103'], ['.strip.person', '141,107,72']]) {
		if (String(painted(mark)) !== want) wrong.push(mark + ': painted ' + painted(mark) + ', not ' + want);
	}
	if (dark) {
		const red = contrast(painted('.strip.red'), mix(page));
		if (red < 4.5) wrong.push('red base: contrast ' + red.toFixed(2) + ' to the page');
		if (!(heights.red > 7)) wrong.push('red base: ' + heights.red + ' px high, not more than 7');
	} else if (heights.red !== 7 || heights.person !== 3.5) {
		wrong.push('strips: ' + heights.red + ' and ' + heights.person + ' px high, not 7 and 3.5');
	}
	const merged = getComputedStyle(legend.querySelector('.bar')).backgroundColor;
	const over = contrast(mix([...page, merged]), mix([...page, fill]));
	if (over < 3) wrong.push('merged: contrast ' + over.toFixed(2) + ' to idle time');
	if (marked.some((n) => getComputedStyle(n).backgroundColor !== fill)) wrong.push('idle: another color than in the legend');
	// Merges in idle time leave the fill to be seen beside them. The demo has
	// no such column, so one gets the highest column of merges for the measure.
	const bar = lines[0].querySelector('.cell .bar').cloneNode();
	bar.style.height = '100%';
	marked[0].append(bar);
	const left = bar.getBoundingClientRect().left - marked[0].getBoundingClientRect().left;
	const right = marked[0].getBoundingClientRect().right - bar.getBoundingClientRect().right;
	const width = bar.getBoundingClientRect().width;
	bar.remove();
	if (!(left >= 1 && right >= 1 && width >= 3)) {
		wrong.push('merges in idle time: ' + [left, width, right].map((n) => n.toFixed(1)).join(', ') + ' px of fill, merges, fill');
	}
	return [...new Set(wrong)].join('; ');
})()`

// What was merged and both kinds of trouble stand out of the page, light and
// dark, red base and needs a person differ by more than their color, and the
// fill of idle time stays behind them on a light page, below 3 to 1. On a dark
// one it and the red base have at least 4.5 to 1.
func TestTheMarksOfTheTimeGridStandOut(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		for _, width := range []int{1280, 400} {
			b.viewport(width)
			for _, p := range demoPages {
				// The control room has the time grid with its legend.
				if p.route != "" {
					continue
				}
				path := b.open(p, theme)
				at := fmt.Sprintf("%s at %d px, %s", path, width, theme)
				b.Until(at+": the grid", `document.querySelector('app-activity-lines .cell') !== null`, 5*time.Second)
				b.Screenshot(fmt.Sprintf("grid-%d-%s.png", width, theme))
				got, err := b.Evaluate(gridMarks)
				if text, ok := got.(string); err != nil || !ok || text != "" {
					t.Errorf("%s: %v %v", at, got, err)
				}
			}
		}
	}
}
