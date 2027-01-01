/**
 * The look of the four marks of the time grid (docs/STYLEGUIDE.md, "The time grid"), for the
 * columns (ActivityLines) and the legend (ActivityLegend) alike. A red base and what needs a person
 * differ by height and not by color alone.
 */
export const marks = `
  .idle {
    background: color-mix(in srgb, var(--h-badge-info-background) 45%, transparent);
  }
  .bar {
    background: var(--h-text-color);
  }
  .strip {
    height: 0.5rem;
    margin-top: 1px;
    /* The high strip of the dark theme is as high as a swatch of the legend, which must not shrink it. */
    flex-shrink: 0;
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
  /*
   * A dark page swallows the muted colors: idle time and a red base are saturated there, and the red
   * strip is higher. Merges are white, which stands out of that blue.
   */
  :host-context(.app-dark) .idle {
    background: var(--h-blue-500);
  }
  :host-context(.app-dark) .bar {
    background: var(--h-surface-0);
  }
  :host-context(.app-dark) .red {
    background: var(--h-red-500);
  }
  :host-context(.app-dark) .strip {
    height: 0.75rem;
  }
  :host-context(.app-dark) .strip.person {
    height: 0.25rem;
    margin-top: calc(0.5rem + 1px);
  }
  /* Merges in idle time leave the fill to be seen beside them. */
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
