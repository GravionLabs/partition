import { readdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { manualText } from './manual-pages';

/**
 * The words the manual of the web app puts in bold that no source of the app writes as a text of
 * their own, each with its reason.
 */
const noText: Record<string, string> = {
  '2 kept worktrees, 1.4 GB on disk': 'an example of a line the app puts together from the numbers',
  'A document the app names': 'the lead of a point of the help, not a text of the app',
  'A figure': 'the lead of a point of the help, not a text of the app',
  'also waits for #n': 'the app puts it together from its words also waits for and the references of the blockers',
  'About lead time': 'the name of a help button, which the app puts together from the name of the figure',
  Checks: 'the tag of a step, which the app writes from the name of the step',
  'Cmd K': 'keys of the keyboard',
  'Ctrl K': 'keys of the keyboard',
  End: 'a key of the keyboard',
  Fit: 'the button of the diagram of Helix',
  'Holds up 4 · needs you': 'an example of the line of a group, which the app puts together from the number and the marks',
  Home: 'a key of the keyboard',
  'In force: 10 (default)': 'hx-field of Helix writes it, for the inherited state',
  Implement: 'the tag of a step, which the app writes from the name of the step',
  'Mark 3 issues as ready': 'an example of the button, whose label the app puts together from the number of issues',
  'In force: … (instance)': 'hx-field of Helix writes it, for the inherited state',
  'In force: … (default)': 'hx-field of Helix writes it, for the inherited state',
  Merge: 'the tag of a step, which the app writes from the name of the step',
  Overridden: 'hx-field of Helix writes it, for the inherited state',
  Reset: 'hx-field of Helix writes it, for the inherited state',
  'Version unknown': 'the app puts it together from its word Version and unknown',
  'Your name in the top bar': 'the lead of a point of the help: the button shows the name of the person',
};

const app = fileURLToPath(new URL('../../web/src/app/', import.meta.url));

/** The sources of the app without tests, comments and imports, each run of white space as one space. */
function appTexts() {
  return readdirSync(app, { recursive: true, encoding: 'utf8' })
    .filter((file) => /\.(ts|html)$/.test(file) && !file.endsWith('.spec.ts'))
    .map((file) =>
      readFileSync(app + file, 'utf8')
        .replace(/\/\*[\s\S]*?\*\/|<!--[\s\S]*?-->/g, ' ')
        .replace(/(^|\s)\/\/( .*)?$/gm, '$1')
        .replace(/^import .*$/gm, ''),
    )
    .join('\n;\n')
    .replace(/\s+/g, ' ');
}

/**
 * Whether the sources write the words as a text: between the marks that begin and end a string, a
 * template or the content of an element, not as a part of a longer text or of a name. What the manual
 * writes for a part the app fills in (a number, `#n`, `owner/repo`, `…`) may be anything.
 */
function isText(sources: string, words: string) {
  const filled = /…|#n\b|owner\/repo|\d+(?:\.\d+)?/;
  const any = '(?:[^<>\'"`]|\\{\\{[^}]*\\}\\}|\\$\\{[^}]*\\})*?';
  const pattern = words
    .split(filled)
    .map((part) => part.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
    .join(any)
    // A quote may be escaped in a string.
    .replaceAll("'", "\\\\?'");
  return new RegExp(`(?:^|[>'"\`{}]) ?${pattern}[.:]? ?(?:$|[<'"\`{}@]|\\$\\{)`).test(sources);
}

/** What a Markdown text names in bold, outside code. */
function boldWords(markdown: string) {
  const text = markdown
    .replace(/^[ \t]*(```|~~~)[\s\S]*?^[ \t]*\1[ \t]*$/gm, '')
    .replace(/`[^`\n]*`/g, '')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1');
  return [...new Set([...text.matchAll(/\*\*([^*\n]+)\*\*/g)].map(([, words = '']) => words))];
}

/** What is wrong between the words in bold of a text, the app and the list of those that are none. */
function wrong(sources: string, markdown: string, listed = noText) {
  const words = boldWords(markdown);
  return [
    ...words.flatMap((word) => {
      const found = isText(sources, word);
      if (!found && !(word in listed)) return [`**${word}** is no text of the app`];
      if (found && word in listed) return [`${word} is listed, but is a text of the app`];
      return [];
    }),
    ...Object.entries(listed).flatMap(([word, reason]) => {
      if (!words.includes(word)) return [`${word} is listed, but the manual does not name it in bold`];
      return reason === '' ? [`${word} is listed without a reason`] : [];
    }),
  ];
}

describe('the words in bold of the manual of the web app', () => {
  const sources = appTexts();
  const markdown = manualText();

  it('are texts of the app, so that the manual follows when the app renames one', () => {
    expect(boldWords(markdown).length).toBeGreaterThan(100);
    expect(wrong(sources, markdown)).toEqual([]);
  });

  it('are not found as a part of another text or of a name', () => {
    const app = `<button> Give back </button> label: 'Pause', <h2>Open pull request #{{ n }}</h2> \`Solve it in #\${n}\` class Workers {} title="Needs you"`;
    for (const words of ['Give back', 'Pause', 'Open pull request #n', 'Solve it in #n', 'Needs you']) {
      expect(isText(app, words), words).toBe(true);
    }
    for (const words of ['Give', 'back', 'Workers', 'Unpause', 'Open pull request']) {
      expect(isText(app, words), words).toBe(false);
    }
  });

  it('are held to a renamed button and to a list that says what is so', () => {
    const app = `<button>Pause</button>`;
    expect(wrong(app, '**Pause** and **Stop**', {})).toEqual(['**Stop** is no text of the app']);
    expect(wrong(app, '**Pause**', { Pause: 'x', Old: 'x' })).toEqual([
      'Pause is listed, but is a text of the app',
      'Old is listed, but the manual does not name it in bold',
    ]);
    expect(wrong(app, '**Stop**', { Stop: '' })).toEqual(['Stop is listed without a reason']);
  });
});
