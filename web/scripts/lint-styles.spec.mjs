import assert from 'node:assert/strict';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { after, test } from 'node:test';

import { lintStyles } from './lint-styles.mjs';

const folders = [];
after(() => folders.forEach((folder) => rmSync(folder, { recursive: true })));

/** The findings for the files, each as `name:line rule`. */
async function findings(files) {
  const folder = mkdtempSync(join(tmpdir(), 'styles-'));
  folders.push(folder);
  for (const [name, text] of Object.entries(files)) writeFileSync(join(folder, name), text);
  return (await lintStyles(folder)).map((finding) =>
    finding.replace(`${folder}/`, '').replace(/:(\d+):\d+ .*\((.*)\)$/s, ':$1 $2'),
  );
}

const color = '--h-button-outlined-danger-color: red;';
const rule = 'property-disallowed-list';

test('a color of a control is found wherever the styles are', async () => {
  const got = await findings({
    'sheet.css': `:host {\n  ${color}\n}\n`,
    'inline.ts': `@Component({\n  styles: \`\n    :host { ${color} }\n  \`,\n})\nclass A {}\n`,
    'named.ts': `export const shared = \`\n  :host { ${color} }\n\`;\n`,
    'uses.ts': `@Component({ styles: [shared, \`p {}\`] })\nclass B {}\n`,
    'template.ts': `@Component({\n  template: \`<p style="${color}">x</p>\`,\n})\nclass C {}\n`,
    'host.ts': `@Component({ host: { style: '${color}' } })\nclass D {}\n`,
  });
  assert.deepEqual(got, [
    `host.ts:1 ${rule}`,
    `inline.ts:3 ${rule}`,
    `named.ts:2 ${rule}`,
    `sheet.css:2 ${rule}`,
    `template.ts:2 ${rule}`,
  ]);
});

test('what is no style is not read, nor are the tests', async () => {
  const got = await findings({
    'format.ts': `const usd = { style: 'currency' };\nconst marks = ['a b'];\n`,
    'binding.ts': `@Component({ template: \`<p [style.width.px]="w">x</p>\` })\nclass A {}\n`,
    'a.spec.ts': `@Component({ styles: ':host { ${color} }' })\nclass B {}\n`,
    'empty.ts': '',
  });
  assert.deepEqual(got, []);
});
