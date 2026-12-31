import type { ReadRedBase, ReadWorker } from "./data/read";

/** A warning of the status bar: its words, and the detail that a pointer or the list shows. */
export interface Warning {
  readonly words: string;
  readonly detail: string;
}

/** The warning about red bases: one by its repository, more by their number; none without one. */
export function redBasesWarning(red: readonly ReadRedBase[]): Warning | null {
  if (!red.length) {
    return null;
  }
  return {
    words:
      red.length === 1
        ? `The base of ${red[0].repo} is red`
        : `${red.length} bases are red`,
    detail: red.map((b) => `${b.repo}: ${b.branch}`).join(", "),
  };
}

/** The warning about workers that run another version than the dispatcher; none without one. */
export function differingWarning(
  workers: readonly ReadWorker[],
): Warning | null {
  const found = workers.filter((w) => w.version_differs);
  if (!found.length) {
    return null;
  }
  // Two users may give a worker the same name.
  const names = found.map((w) =>
    workers.some((o) => o !== w && o.name === w.name)
      ? `${w.user}/${w.name}`
      : w.name,
  );
  return {
    words: `${names.join(", ")} ${found.length === 1 ? "runs" : "run"} another version`,
    detail: found
      .map((w, i) => `${names[i]}: ${w.version ?? "unknown"}`)
      .join(", "),
  };
}

/** What the number of warnings says to a screen reader, such as "2 warnings, open the list". */
export function warningsWords(count: number): string {
  return `${count} ${count === 1 ? "warning" : "warnings"}, open the list`;
}
