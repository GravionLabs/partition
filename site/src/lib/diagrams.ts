// Draws the diagrams of a page. pages.mjs writes each Mermaid block as a figure that holds the
// source and a link to GitHub. The figure shows the link whenever its diagram cannot be drawn.

/** What is used of Mermaid. */
export interface Mermaid {
  initialize(config: {
    startOnLoad: boolean;
    securityLevel: 'strict';
    suppressErrorRendering: boolean;
    theme: 'default' | 'dark';
  }): void;
  render(id: string, source: string): Promise<{ svg: string }>;
}

/** Calls `changed` when the theme of the page is another one. */
export type Watch = (root: HTMLElement, changed: () => void) => void;

const watchTheme: Watch = (root, changed) => {
  new MutationObserver(changed).observe(root, { attributeFilter: ['data-theme'] });
};

/** Mermaid replaces an element with the id of a drawing, so that every drawing has its own. */
let drawings = 0;

/** The diagram of a figure, at its own size and with its name. */
async function view(figure: HTMLElement, mermaid: Mermaid): Promise<HTMLElement> {
  const { svg } = await mermaid.render(`diagram-${++drawings}`, figure.dataset['diagram'] ?? '');
  const name = figure.dataset['name'] ?? 'Diagram';
  const box = figure.ownerDocument.createElement('div');
  // `not-content` keeps the spacing of the text out of the labels of the diagram.
  box.className = 'diagram-view not-content';
  // A box that scrolls must be reachable with the keyboard.
  box.tabIndex = 0;
  box.setAttribute('role', 'region');
  box.setAttribute('aria-label', name);
  box.innerHTML = svg;
  const drawing = box.querySelector('svg');
  if (drawing !== null) {
    drawing.setAttribute('role', 'img');
    drawing.setAttribute('aria-label', name);
    drawing.removeAttribute('aria-roledescription');
    // Mermaid shrinks a diagram to the width of its box; the width of the view box is its own size.
    const width = Number(drawing.getAttribute('viewBox')?.split(/[\s,]+/)[2]);
    if (width > 0) {
      drawing.style.width = `${width}px`;
      drawing.style.maxWidth = 'none';
    }
  }
  return box;
}

/**
 * Draws the figures in the theme of `root`, and again when the theme changes. The drawings run
 * one after the other, so that the last one has the theme the reader chose last.
 */
export function keepDiagrams(figures: HTMLElement[], mermaid: Mermaid, root: HTMLElement, watch: Watch = watchTheme): Promise<void> {
  const links = new Map(figures.map((figure) => [figure, [...figure.childNodes]]));
  let drawn: string | undefined;
  const draw = async () => {
    const theme = root.dataset['theme'] === 'dark' ? 'dark' : 'default';
    if (theme === drawn) return;
    drawn = theme;
    mermaid.initialize({ startOnLoad: false, securityLevel: 'strict', suppressErrorRendering: true, theme });
    for (const [figure, link] of links) {
      try {
        figure.replaceChildren(await view(figure, mermaid));
      } catch (error) {
        console.warn(`${figure.dataset['name']} cannot be drawn:`, error);
        figure.replaceChildren(...link);
      }
    }
  };
  let queue = draw();
  watch(root, () => {
    queue = queue.then(draw);
  });
  return queue;
}
