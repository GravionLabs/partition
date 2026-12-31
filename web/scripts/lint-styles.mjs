// Runs Stylelint over every style of web/src: the CSS files, and the styles a TypeScript file holds,
// which Stylelint does not read by itself (docs/STYLEGUIDE.md, "Accessibility").

import { globSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

import stylelint from 'stylelint';

import { inlineStyles, styleNames } from './inline-styles.mjs';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');

/** Lints the CSS files and the inline styles below `folder`; returns Stylelint's report as text. */
export async function lintStyles(folder) {
  const read = (file) => ({ file, text: readFileSync(file, 'utf8') });
  const files = globSync('**/*.{ts,css}', { cwd: folder })
    .filter((name) => !name.endsWith('.spec.ts'))
    .sort()
    .map((name) => read(join(folder, name)));
  const names = styleNames(files.filter(({ file }) => file.endsWith('.ts')));
  const results = [];
  for (const { file, text } of files) {
    const code = file.endsWith('.ts') ? inlineStyles(file, text, names) : text;
    if (!code.trim()) continue;
    const linted = await stylelint.lint({
      code,
      // The overrides of the configuration go by the name of the file.
      codeFilename: file,
      configFile: join(root, 'stylelint.config.mjs'),
      configBasedir: root,
    });
    results.push(...linted.results);
  }
  return results.flatMap((result) =>
    [...result.warnings, ...result.invalidOptionWarnings].map(
      (w) => `${result.source}:${w.line ?? 0}:${w.column ?? 0} ${w.text}`,
    ),
  );
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const findings = await lintStyles(join(root, 'src'));
  for (const finding of findings) console.error(finding);
  if (findings.length) process.exitCode = 1;
}
