// The prompt sections of the body. A line `## role: <name>` opens the section `<name>`; it ends before the next such
// line or at the end of the body. A line in a code fence opens nothing; fences are those of CommonMark: a run of three
// or more backticks or tildes opens one (no backtick may follow on the line of a backtick fence), and a run of the same
// character, at least as long and followed by nothing, closes it. Text before the first section belongs to no
// prompt.

const HEADING = /^## role:(.*)$/;
const OPENING = /^\s*(?:(`{3,})[^`]*|(~{3,}).*)$/;
const CLOSING = /^\s*(`{3,}|~{3,})\s*$/;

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
    if (fence) {
      if (CLOSING.exec(line)?.[1]?.startsWith(fence)) fence = undefined;
    } else {
      const opening = OPENING.exec(line);
      fence = opening?.[1] ?? opening?.[2];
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
