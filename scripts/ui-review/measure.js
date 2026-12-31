// Measures what the page shows now, or the open dialog of it. ui-review.mjs and
// a test of internal/browsertest evaluate this file in the page.
(() => {
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = 1;
  const cv = canvas.getContext('2d', { willReadFrequently: true });
  const rgb = (c) => {
    cv.clearRect(0, 0, 1, 1);
    cv.fillStyle = c;
    cv.fillRect(0, 0, 1, 1);
    const d = cv.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3] / 255];
  };
  const over = (a, b) => [0, 1, 2].map((i) => a[i] * a[3] + b[i] * (1 - a[3])).concat(1);
  const background = (e) => {
    const layers = [];
    for (; e; e = e.parentElement) {
      const c = rgb(getComputedStyle(e).backgroundColor);
      if (c[3] > 0) {
        layers.push(c);
        if (c[3] >= 0.999) break;
      }
    }
    return layers.reverse().reduce((under, c) => over(c, under), [255, 255, 255, 1]);
  };
  const luminance = (c) => {
    const f = (v) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]);
  };
  const contrast = (a, b) => {
    const [x, y] = [luminance(a), luminance(b)];
    return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
  };
  const hex = (c) => '#' + c.slice(0, 3).map((v) => Math.round(v).toString(16).padStart(2, '0')).join('');
  const visible = (e) => {
    const r = e.getBoundingClientRect();
    return r.width > 1 && r.height > 1 && getComputedStyle(e).visibility !== 'hidden' && !e.closest('[aria-hidden=true]');
  };
  const selector = (e) => {
    const parts = [];
    for (let n = e; n && parts.length < 3; n = n.parentElement) {
      const first = typeof n.className === 'string' ? n.className.trim().split(/\s+/)[0] : '';
      parts.unshift(n.tagName.toLowerCase() + (first ? '.' + first : ''));
    }
    return parts.join('>');
  };
  const name = (e) => (e.ariaLabel || e.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 60);
  // How much larger or smaller than its CSS says the element is drawn, as in a
  // diagram that is zoomed.
  const scale = (e) => {
    if (e instanceof SVGElement && e.getScreenCTM) {
      const m = e.getScreenCTM();
      return m ? Math.hypot(m.a, m.b) : 1;
    }
    let factor = 1;
    for (let n = e; n; n = n.parentElement) {
      const s = getComputedStyle(n);
      if (s.transform !== 'none') {
        const m = new DOMMatrix(s.transform);
        factor *= Math.hypot(m.a, m.b);
      }
      if (s.scale !== 'none') factor *= parseFloat(s.scale);
      factor *= parseFloat(s.zoom) || 1;
    }
    return factor;
  };

  const dialog = [...document.querySelectorAll('[role="dialog"], [role="alertdialog"]')].filter(visible).pop();
  const root = dialog ?? document.body;
  const elements = [...root.querySelectorAll('*')].filter(visible);

  const lowText = {};
  const fontSizes = {};
  const smallText = [];
  const cutOff = [];
  const smallTargets = [];
  const borders = {};
  for (const e of elements) {
    const s = getComputedStyle(e);
    const own = [...e.childNodes]
      .filter((n) => n.nodeType === 3 && n.textContent.trim())
      .map((n) => n.textContent.trim())
      .join(' ');
    if (own) {
      const size = Math.round(parseFloat(s.fontSize) * scale(e) * 10) / 10;
      fontSizes[size] = (fontSizes[size] || 0) + 1;
      if (size < 12) smallText.push({ size, text: own.slice(0, 60), selector: selector(e) });
      const under = background(e);
      const color = over(rgb(e instanceof SVGElement ? s.fill : s.color), under);
      const ratio = contrast(color, under);
      const large = size >= 24 || (size >= 18.66 && Number(s.fontWeight) >= 700);
      // Also what passes narrowly, to be looked at.
      if (ratio < (large ? 3 : 4.5) + 1) {
        const key = `${hex(color)} on ${hex(under)}${large ? ' large' : ''}`;
        lowText[key] ??= {
          ratio: +ratio.toFixed(2), needs: large ? 3 : 4.5, count: 0, text: own.slice(0, 40), selector: selector(e),
          disabled: e.closest(':disabled, [aria-disabled=true]') !== null,
        };
        lowText[key].count++;
      }
      const clipped = (overflow) => /hidden|clip/.test(overflow);
      if ((e.scrollWidth > e.clientWidth + 1 && clipped(s.overflowX)) || (e.scrollHeight > e.clientHeight + 1 && clipped(s.overflowY))) {
        cutOff.push({ text: own.slice(0, 70), selector: selector(e) });
      }
    }
    if (e.matches('a[href],button,input,select,textarea,[role=button],[role=tab],[role=checkbox],[role=combobox],[tabindex="0"]')) {
      const r = e.getBoundingClientRect();
      if ((r.width < 24 || r.height < 24) && s.display !== 'inline') {
        smallTargets.push({ width: Math.round(r.width), height: Math.round(r.height), name: name(e), selector: selector(e) });
      }
      if (e.matches('input,select,textarea,button,[role=combobox],[role=checkbox]') && parseFloat(s.borderTopWidth) > 0) {
        const under = background(e.parentElement);
        const color = over(rgb(s.borderTopColor), under);
        // A transparent border is none.
        if (rgb(s.borderTopColor)[3] > 0) {
          borders[`${e.tagName.toLowerCase()} ${hex(color)} on ${hex(under)}`] ??= {
            ratio: +contrast(color, under).toFixed(2), needs: 3, selector: selector(e),
          };
        }
      }
    }
  }

  // Entries that reach out of the window or out of their bar, the outermost of
  // each.
  const outside = [];
  const reported = [];
  const report = (e, of) => {
    if (reported.some((r) => r.contains(e))) return;
    reported.push(e);
    outside.push({ of, name: name(e), selector: selector(e) });
  };
  const bars = 'header, nav, [role=toolbar], [role=tablist], [role=menubar]';
  for (const bar of [root, ...elements].filter((e) => e.matches(bars))) {
    const b = bar.getBoundingClientRect();
    for (const e of [...bar.querySelectorAll('*')].filter(visible)) {
      const r = e.getBoundingClientRect();
      // What hangs below or above a bar, such as a menu, is none of its entries.
      if (r.top < b.bottom && r.bottom > b.top && (r.left < b.left - 1 || r.right > b.right + 1)) report(e, selector(bar));
    }
  }
  const scrolls = (e) => {
    for (let n = e.parentElement; n && n !== document.body && n !== document.documentElement; n = n.parentElement) {
      if (getComputedStyle(n).overflowX !== 'visible') return true;
    }
    return false;
  };
  for (const e of elements) {
    const r = e.getBoundingClientRect();
    if ((r.right > innerWidth + 1 || r.left < -1) && !scrolls(e)) report(e, 'window');
  }

  return {
    dialog: dialog ? name(dialog.querySelector('h1, h2, [role=heading]') ?? dialog) : undefined,
    heading: document.querySelector('h1')?.textContent.trim(),
    lowText, borders, fontSizes, smallText, smallTargets, cutOff, outside,
    sideways: document.documentElement.scrollWidth - innerWidth,
  };
})()
