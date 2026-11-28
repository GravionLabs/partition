// The prompt sections of the body. A line `## role: <name>` opens the section `<name>`; it ends before the next such
// line or at the end of the body. A line in a code fence opens nothing. Text before the first section belongs to no
// prompt.

const HEADING = /^## role:(.*)$/;

export interface Sections {
  /** Section name to its trimmed text. */
  sections: Map<string, string>;
  /** Names opened more than once. */
  duplicates: string[];
}

export function splitSections(body: string): Sections {
  const lines = new Map<string, string[]>();
  const duplicates: string[] = [];
  let current: string[] | undefined;
  let fence: string | undefined;
  for (const line of body.split('\n')) {
    const marker = /^\s*(`{3,}|~{3,})/.exec(line)?.[1];
    if (marker) {
      if (!fence) fence = marker;
      else if (marker.startsWith(fence)) fence = undefined;
    }
    const name = fence ? undefined : HEADING.exec(line)?.[1]?.trim();
    if (name === undefined) {
      current?.push(line);
      continue;
    }
    if (lines.has(name)) duplicates.push(name);
    current = [];
    lines.set(name, current);
  }
  const sections = new Map([...lines].map(([name, text]) => [name, text.join('\n').trim()]));
  return { sections, duplicates };
}
