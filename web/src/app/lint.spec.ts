// Holds the configuration of `npm run lint` to the rules of Helix for buttons and forms: each
// one fails a template of the app that breaks it, also an inline one.
import { spawnSync } from 'node:child_process';
import { resolve } from 'node:path';

// `ng test` runs in web/.
const eslint = resolve(process.cwd(), 'node_modules/eslint/bin/eslint.js');

/** The rules that fail a component with this inline template, under the configuration of the app. */
function failing(template: string): string[] {
  const source = `import { Component } from '@angular/core';

@Component({ selector: 'app-probe', template: \`${template}\` })
export class Probe {}
`;
  const run = spawnSync(
    process.execPath,
    [eslint, '--stdin', '--stdin-filename', 'src/app/probe.ts', '--format', 'json'],
    { input: source, encoding: 'utf8' },
  );
  const [result] = JSON.parse(run.stdout) as [
    { messages: { ruleId: string; severity: number }[] },
  ];
  return result.messages.filter((m) => m.severity === 2).map((m) => m.ruleId);
}

describe('npm run lint', () => {
  it.each([
    ['helix/button-look', '<button hx-button type="button" variant="text">a</button>'],
    ['helix/button-look', '<button hx-button type="button" severity="info">a</button>'],
    [
      'helix/one-primary-button',
      '<button hx-button type="button">a</button><button hx-button type="button">b</button>',
    ],
    ['helix/form-directive', '<form><hx-field label="a" /></form>'],
    ['helix/no-raw-control', '<input hx-input type="number" aria-label="a" />'],
    ['helix/no-raw-control', '<fieldset></fieldset>'],
  ])(
    'fails with %s on %s',
    (rule, template) => {
      expect(failing(template)).toContain(rule);
    },
    60_000,
  );
});
