import { readdirSync, readFileSync } from 'node:fs';

/** The files of the manual of the web app: the entry and the pages it is split into. */
export const manualPages = readdirSync(new URL('../../docs/', import.meta.url))
  .filter((file) => /^web-app(-[a-z-]+)?\.md$/.test(file))
  .sort();

/** The text of all pages of the manual, one after the other. */
export function manualText() {
  return manualPages.map((file) => readFileSync(new URL(`../../docs/${file}`, import.meta.url), 'utf8')).join('\n');
}
