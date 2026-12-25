/** The text of a Helix select, which is its chosen option. */
export const chosen = (id: string) =>
  document.getElementById(id)!.textContent!.replace(/\s+/g, ' ').trim();

/** Picks in the Helix select with this id the option with this label. The app is in the document. */
export async function pick(
  id: string,
  label: string,
  settle: () => Promise<void>,
): Promise<void> {
  // The list scrolls to its option; jsdom has no layout.
  Element.prototype.scrollIntoView ??= () => undefined;
  document.getElementById(id)!.click();
  await settle();
  [...document.querySelectorAll<HTMLElement>('[role="option"]')]
    .find((o) => o.textContent!.replace(/\s+/g, ' ').trim() === label)!
    .click();
  await settle();
}
