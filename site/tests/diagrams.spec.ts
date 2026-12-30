import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { keepDiagrams, type Mermaid } from '../src/lib/diagrams';

/** Stand-ins for the elements of a page: what the drawing reads and writes of them. */
function element() {
  const attributes = new Map<string, string>();
  return {
    attributes,
    style: {} as Record<string, string>,
    setAttribute: (name: string, value: string) => attributes.set(name, value),
    getAttribute: (name: string) => attributes.get(name) ?? null,
    removeAttribute: (name: string) => attributes.delete(name),
  };
}

function figure(source: string) {
  const figure = {
    dataset: { diagram: source, name: `Diagram: ${source}` },
    childNodes: ['link'] as unknown[],
    replaceChildren: (...nodes: unknown[]) => (figure.childNodes = nodes),
    ownerDocument: {
      createElement: () => {
        const drawing = element();
        drawing.setAttribute('viewBox', '0 0 912.5 300');
        drawing.setAttribute('aria-roledescription', 'stateDiagram');
        return { ...element(), className: '', tabIndex: -1, innerHTML: '', drawing, querySelector: () => drawing };
      },
    },
  };
  return figure;
}

interface View {
  className: string;
  tabIndex: number;
  innerHTML: string;
  attributes: Map<string, string>;
  drawing: ReturnType<typeof element>;
}

const shown = (f: ReturnType<typeof figure>) => f.childNodes[0] as View;

function setup(sources: string[], theme = 'light') {
  const figures = sources.map(figure);
  const root = { dataset: { theme } };
  let change = () => {};
  let current = '';
  const ids: string[] = [];
  const mermaid: Mermaid = {
    initialize: vi.fn((config) => (current = config.theme)),
    render: async (id, source) => {
      ids.push(id);
      if (source === 'broken') throw new Error('parse error');
      return { svg: `<svg>${source} ${current}</svg>` };
    },
  };
  const done = keepDiagrams(figures as unknown as HTMLElement[], mermaid, root as unknown as HTMLElement, (_, changed) => (change = changed));
  /** Sets the theme as the theme select does and waits for the drawing that follows. */
  const choose = async (next: string) => {
    root.dataset.theme = next;
    change();
    await new Promise((resolve) => setTimeout(resolve));
  };
  return { figures, mermaid, ids, done, choose };
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe('the diagrams of a page', () => {
  it('are drawn in place of their links, at their own size and with a name', async () => {
    const { figures, done } = setup(['a', 'b']);
    await done;
    expect(figures.map((f) => shown(f).innerHTML)).toEqual(['<svg>a default</svg>', '<svg>b default</svg>']);
    const view = shown(figures[0]!);
    expect(view.className).toBe('diagram-view not-content');
    expect(view.tabIndex).toBe(0);
    expect(view.attributes.get('aria-label')).toBe('Diagram: a');
    expect(view.drawing.attributes.get('role')).toBe('img');
    expect(view.drawing.attributes.get('aria-label')).toBe('Diagram: a');
    expect(view.drawing.attributes.has('aria-roledescription')).toBe(false);
    expect(view.drawing.style).toEqual({ width: '912.5px', maxWidth: 'none' });
  });

  it('start dark on a dark page and follow the theme, each drawing with its own id', async () => {
    const { figures, ids, done, choose } = setup(['a'], 'dark');
    await done;
    expect(shown(figures[0]!).innerHTML).toBe('<svg>a dark</svg>');
    await choose('light');
    expect(shown(figures[0]!).innerHTML).toBe('<svg>a default</svg>');
    await choose('dark');
    expect(shown(figures[0]!).innerHTML).toBe('<svg>a dark</svg>');
    expect(new Set(ids).size).toBe(3);
  });

  it('end in the theme chosen last when it changes while they are drawn', async () => {
    const { figures, mermaid, done, choose } = setup(['a', 'b']);
    const changes = [choose('dark'), choose('light'), choose('dark')];
    await Promise.all([done, ...changes]);
    expect(figures.map((f) => shown(f).innerHTML)).toEqual(['<svg>a dark</svg>', '<svg>b dark</svg>']);
    expect(mermaid.initialize).toHaveBeenCalledTimes(2);
  });

  it('keep the link of a diagram that cannot be drawn and draw the others', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const { figures, done, choose } = setup(['broken', 'b']);
    await done;
    await choose('dark');
    expect(figures[0]!.childNodes).toEqual(['link']);
    expect(shown(figures[1]!).innerHTML).toBe('<svg>b dark</svg>');
    expect(warn).toHaveBeenCalledWith('Diagram: broken cannot be drawn:', expect.any(Error));
  });
});

describe('the code that draws', () => {
  it('is loaded only by a page with a diagram', () => {
    const component = readFileSync(new URL('../src/components/MarkdownContent.astro', import.meta.url), 'utf8');
    expect(component).not.toMatch(/^\s*import .*(mermaid|lib\/diagrams)/m);
    expect(component).toMatch(/if \(figures\.length > 0\) \{\s*Promise\.all\(\[import\('mermaid'\), import\('\.\.\/lib\/diagrams'\)\]\)/);
  });
});
