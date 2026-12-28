import type { ReadPrompt, ReadPromptText } from '../data/read-prompts';

/** Where the text in force is from. */
export const sources: Record<ReadPrompt['source'], string> = {
  default: 'Default',
  file: 'File of the configuration',
  stored: 'Stored text',
};

/** Where a text in force is from and, when there are several, where it holds. */
export function heldBy(t: ReadPromptText): string {
  return t.where?.length ? `${sources[t.source]}: ${t.where.join(', ')}` : sources[t.source];
}

/** The text in force; the first when the configuration has several. */
export function current(p: ReadPrompt): string {
  return p.texts[0]?.text ?? '';
}

/** The text a removal leaves: that of the configuration or the default. */
export function unstored(p: ReadPrompt): string {
  return (p.otherwise ?? p.texts)[0]?.text ?? '';
}

/** What was in force before the version at `index`, the newest first. */
export function before(p: ReadPrompt, index: number): string {
  return p.versions?.[index + 1]?.text ?? unstored(p);
}
