/** Of app-rows, where there is room: an entry is one line, and its parts stand in columns. */
export const columnStyles = `
  @container (width >= 40rem) {
    /* One line each: fixed or shared widths, so the columns of both lists are aligned. */
    :host(.lines) li {
      grid-template-columns:
        [c-number] 3rem [c-title] minmax(0, 3fr)
        [c-tag] 7.5rem [c-line] minmax(0, 2fr) [c-age] 4.75rem [c-end] 2rem;
      column-gap: var(--h-space-2);
      align-items: center;
    }
    /*
     * The title has three fifths of what 24.25rem and six gaps leave: the fixed columns, and 7rem
     * for the repository. What the repository takes above those 7rem, the reason gives. At its
     * narrowest the repository still holds a name of 24 letters, also in a wide font such as DejaVu
     * Sans; its owner is cut off first.
     */
    :host(.lines.repos) li {
      grid-template-columns:
        [c-number] 3rem [c-title] calc((100% - 24.25rem - 6 * var(--h-space-2)) * 0.6)
        [c-repo] clamp(11rem, 22%, 14rem)
        [c-tag] 7.5rem [c-line] minmax(0, 1fr) [c-age] 4.75rem [c-end] 2rem;
    }
    :host(.lines) a.hx-list-row {
      align-items: center;
    }
    :host(.lines) .facts {
      display: contents;
    }
    :host(.lines) .main {
      display: flex;
      align-items: center;
    }
    :host(.lines) .main > * {
      flex: none;
    }
    :host(.lines) .main strong {
      flex: 0 1 auto;
      min-width: 0;
    }
    :host(.lines) :is(strong, .repo, .line, .waits) {
      min-width: 0;
      overflow: hidden;
      white-space: nowrap;
      text-overflow: ellipsis;
    }
    /* The keyboard reads what is cut off in the row it is on; the pointer by its title. */
    :host(.lines) a:focus-visible :is(strong, .repo, .line) {
      white-space: normal;
    }
    /* The owner and the name of the focused row wrap as one text, not beside each other. */
    :host(.lines) a:focus-visible .repo {
      display: block;
    }
    /* Its links are reached one by one, and their outline is not to be cut off. */
    :host(.lines) li:has(a:focus-visible) .waits {
      overflow: visible;
      white-space: normal;
    }
    :host(.lines) .repo {
      grid-column: c-repo;
      grid-row: 1;
      display: flex;
    }
    :host(.lines) .step {
      grid-column: c-tag;
      grid-row: 1;
      justify-self: start;
    }
    :host(.lines) .line {
      grid-column: c-line;
      grid-row: 1;
    }
    /* Why it waits has a line of its own, from the title to the end of the row, and wraps. */
    :host(.lines.reason-below) :is(.number, .main) {
      grid-row: 1;
    }
    :host(.lines.reason-below) .line {
      grid-column: c-title / -1;
      grid-row: 2;
      white-space: normal;
    }
    :host(.lines) .waits {
      grid-column: c-line;
      grid-row: 1;
      align-self: center;
      padding-bottom: 0;
    }
    /* The list is the grid, so that its rows share the width of the buttons. */
    :host(.solving) ul {
      display: grid;
      grid-template-columns:
        [c-number] 3rem [c-title] minmax(0, 1fr)
        [c-kind] 7.5rem [c-age] 4.75rem [c-end] auto;
      column-gap: var(--h-space-2);
    }
    :host(.solving) li {
      grid-column: 1 / -1;
      grid-template-columns: subgrid;
    }
    :host(.solving) a.hx-list-row {
      grid-column: 1 / c-end;
      align-items: center;
    }
    :host(.solving) .facts {
      display: contents;
    }
    /* Below the title, which keeps the width a column of the repository would take; it wraps. */
    :host(.solving) .repo {
      grid-column: c-title;
      grid-row: 2;
    }
    :host(.solving.repos) :is(.number, .kind, app-ago) {
      grid-row: 1 / span 2;
    }
    :host(.solving) .kind {
      grid-column: c-kind;
      grid-row: 1;
      justify-self: start;
    }
    :host(.solving) .solve {
      grid-column: c-end;
      grid-row: 1;
      align-self: center;
      justify-self: end;
      padding-bottom: 0;
    }
  }
  @container (width >= 72rem) {
    :host(.solving.repos) ul {
      grid-template-columns:
        [c-number] 3rem [c-title] minmax(0, 1fr) [c-repo] 14rem
        [c-kind] 7.5rem [c-age] 4.75rem [c-end] auto;
    }
    :host(.solving) .repo {
      grid-column: c-repo;
      grid-row: 1;
      display: flex;
      white-space: nowrap;
    }
    :host(.solving) a:focus-visible .repo {
      display: block;
      white-space: normal;
    }
    :host(.solving.repos) :is(.number, .kind, app-ago) {
      grid-row: 1;
    }
  }
`;
