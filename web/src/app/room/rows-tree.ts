/** Of app-rows, for Blocked: the rows below the head of a group stand to the right of it. */
export const treeStyles = `
  /* A step for each step below the head, three at most: a narrow window keeps its titles. */
  li.nested {
    /* A token as the step: the minifier turns a factor with a unit into an invalid division. */
    --indent: calc(min(var(--depth), 3) * var(--h-space-4));
    border-top: 0;
  }
  li.nested :is(.number, .main, .facts, .waits) {
    margin-left: var(--indent);
  }
  li.nested .number {
    white-space: nowrap;
  }
  /* Read, not seen: the structure is not told by indentation alone. */
  .told {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  @container (width >= 40rem) {
    /* In one line it stands in its own column. */
    :host(.lines) li.nested .waits {
      margin-left: 0;
    }
  }
`;
