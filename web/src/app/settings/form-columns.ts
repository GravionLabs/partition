/**
 * The fields of a group of a form of the settings in two columns, and in one below 640 px. Put
 * `columns` on their container, one cell per field; they are read and reached by Tab row by row.
 * The only place that says how many columns a form has (docs/STYLEGUIDE.md).
 */
export const columnStyles = `
  .columns {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-items: start;
    gap: var(--h-space-4);
  }
  .columns > * {
    min-width: 0;
  }
  /* A table of entries, a long text and what holds for the whole group take the whole width. */
  .columns > .wide {
    grid-column: 1 / -1;
  }
  @media (width < 640px) {
    .columns {
      grid-template-columns: minmax(0, 1fr);
    }
  }
`;
