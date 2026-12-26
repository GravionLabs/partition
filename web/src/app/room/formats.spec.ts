// Holds the app to one choice of the format: only format.ts and time.ts format, and only they and
// region.ts, which keeps the choice, may read the language of the browser.
import { readdirSync, readFileSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

// `ng test` runs in web/.
const app = resolve(process.cwd(), 'src/app');
const formatters = ['room/format.ts', 'room/time.ts'];
const readers = [...formatters, 'room/region.ts'];

const formats = /\bIntl\b|\btoLocale\w*/;
const language = /\bnavigator\s*(\?\.|\.)\s*(user)?[lL]anguages?\b/;

/** The files of the app: not its tests, nor what only they use. */
const sources = readdirSync(app, { recursive: true, encoding: 'utf8' })
  .map((file) => relative(app, join(app, file)).replaceAll('\\', '/'))
  .filter((file) => /\.(ts|html)$/.test(file) && !/(\.spec\.ts$|^testing\/)/.test(file));

const holding = (pattern: RegExp) =>
  sources.filter((file) => pattern.test(readFileSync(join(app, file), 'utf8')));

describe('the format of the app', () => {
  it('is made in format.ts and time.ts alone', () => {
    expect(sources).toEqual(expect.arrayContaining(formatters));
    expect(holding(formats).filter((file) => !formatters.includes(file))).toEqual([]);
  });

  it('follows the language of the browser only through the choice of the region', () => {
    expect(sources).toEqual(expect.arrayContaining(readers));
    expect(holding(language).filter((file) => !readers.includes(file))).toEqual([]);
  });

  it('finds what it forbids', () => {
    expect('new Intl.NumberFormat()').toMatch(formats);
    expect('{{ at.toLocaleDateString() }}').toMatch(formats);
    expect('navigator.languages[0]').toMatch(language);
    expect('navigator?.language').toMatch(language);
  });
});
