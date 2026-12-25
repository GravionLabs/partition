/** What the shortcuts need to know of the page: where the focus is, and the rows of the control room. */

/** What takes keys of its own: text fields, and the lists that are searched by typing. */
const fields = [
  'input',
  'textarea',
  'select',
  '[contenteditable]:not([contenteditable="false"])',
  ...['combobox', 'listbox', 'textbox', 'searchbox', 'spinbutton', 'slider', 'menu', 'tree'].map(
    (role) => `[role="${role}"]`,
  ),
].join(',');

export const isField = (target: EventTarget | null) =>
  target instanceof Element && !!target.closest(fields);

/** A dialog is open: it keeps the person, so nothing behind it is reached by a key. */
export const inDialog = (document: Document) => !!document.querySelector('[aria-modal="true"]');

/**
 * Moves the focus to the next (`by` 1) or the previous (-1) row of the control room, the first one
 * when no row has it; false where there is no row. A folded list has none.
 */
export function moveRow(document: Document, by: 1 | -1): boolean {
  const rows = [...document.querySelectorAll('app-control-room app-rows li')].filter(
    (row) => !row.closest('[hidden]'),
  );
  if (!rows.length) {
    return false;
  }
  const at = rows.findIndex((row) => row.contains(document.activeElement));
  const next = at < 0 ? 0 : Math.min(Math.max(at + by, 0), rows.length - 1);
  rows[next].querySelector<HTMLElement>('a')?.focus();
  return true;
}

/** A control of the current page that the palette can move the focus to. */
export interface Control {
  name: string;
  element: HTMLElement;
}

function nameOf(element: HTMLElement): string {
  const document = element.ownerDocument;
  const labelledBy = (element.getAttribute('aria-labelledby') ?? '')
    .split(/\s+/)
    .map((id) => (id ? (document.getElementById(id)?.textContent ?? '') : ''))
    .join(' ');
  const names = [
    element.getAttribute('aria-label'),
    labelledBy,
    (element as HTMLInputElement).labels?.[0]?.textContent,
    element.tagName === 'BUTTON' ? element.textContent : null,
    element.getAttribute('placeholder'),
    element.getAttribute('title'),
  ];
  return names.map((name) => name?.replace(/\s+/g, ' ').trim()).find(Boolean) ?? '';
}

/**
 * The fields and buttons of the page, one for each name. Those of a row of a list or a table are
 * left out: the row is what is looked for, and it is found as an item.
 */
export function controls(document: Document): Control[] {
  const found = new Map<string, HTMLElement>();
  for (const element of document.querySelectorAll<HTMLElement>(
    '.layout-main :is(input:not([type="hidden"]), select, textarea, button, [role="combobox"])',
  )) {
    const name = nameOf(element);
    if (
      name &&
      !found.has(name) &&
      !element.matches(':disabled') &&
      !element.closest('[hidden], [inert], [aria-hidden="true"], li, tbody') &&
      element.checkVisibility?.() !== false
    ) {
      found.set(name, element);
    }
  }
  return [...found].map(([name, element]) => ({ name, element }));
}

/**
 * Gives the control the focus. An Enter that is still held from choosing it does not press it: the
 * palette writes nothing.
 */
export function focusControl(element: HTMLElement): void {
  const held = (event: KeyboardEvent) => {
    if (event.key === 'Enter' && event.repeat) {
      event.preventDefault();
    }
  };
  element.addEventListener('keydown', held);
  element.addEventListener('blur', () => element.removeEventListener('keydown', held), {
    once: true,
  });
  element.focus();
}
