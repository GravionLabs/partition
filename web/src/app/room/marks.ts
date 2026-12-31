/**
 * The look of the four marks of the time grid (docs/STYLEGUIDE.md, "The time grid"), for the
 * columns (ActivityLines) and the legend (ActivityLegend) alike. A red base and what needs a person
 * differ by height and not by color alone.
 */
export const marks = `
  .idle {
    background: repeating-linear-gradient(
      45deg,
      transparent 0 4px,
      color-mix(in srgb, var(--h-form-field-border-color) 40%, transparent) 4px 5px
    );
  }
  .bar {
    background: var(--h-text-color);
  }
  .strip {
    height: 0.5rem;
    margin-top: 1px;
  }
  .red {
    background: var(--h-badge-danger-background);
  }
  .person {
    background: var(--h-message-warn-simple-color);
  }
  /* A lower strip, which ends where a high one ends. */
  .strip.person {
    height: 0.25rem;
    margin-top: calc(0.25rem + 1px);
  }
  /* Merges in idle time leave the hatching to be seen beside them. */
  .idle > .bar {
    margin-inline: 20%;
  }
  /* The marks are colors alone to the eye, which forced colors would take away. */
  .bar,
  .strip,
  .idle {
    forced-color-adjust: none;
  }
`;
