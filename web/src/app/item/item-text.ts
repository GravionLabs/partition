/** How the parts of the item page write their text; each part lists it before its own styles. */
export const itemText = `
  a:not([hx-button]) {
    color: var(--h-primary-color);
  }
  .more {
    font-size: var(--h-font-size-sm);
    color: var(--h-text-muted-color);
  }
  p {
    margin: 0.25rem 0;
  }
  /* Read out, not shown. */
  .unseen {
    position: absolute;
    width: 1px;
    height: 1px;
    margin: 0;
    overflow: hidden;
    clip-path: inset(50%);
  }
`;
