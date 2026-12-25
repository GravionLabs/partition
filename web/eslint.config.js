import js from '@eslint/js';
import helix, { helixAllow } from '@gravionlabs/helix-lint/eslint';
import angular from 'angular-eslint';
import tseslint from 'typescript-eslint';

/**
 * The rules of docs/STYLEGUIDE.md for the CSS in a component: a text that matches is banned in
 * every string of a source file.
 */
const styleBans = [
  {
    pattern: '(^|[\\s;{])opacity\\s*:',
    message:
      'No opacity (docs/STYLEGUIDE.md, "Secondary text"): use color: var(--h-text-muted-color).',
  },
  {
    pattern: '--h-(color-)?(amber|orange|yellow)-[0-9]',
    message:
      'No amber palette step (Helix color.md, "Status"): use the --h-message-warn-* tokens, hx-message or hx-tag.',
  },
].flatMap(({ pattern, message }) => [
  { selector: `Literal[value=/${pattern}/]`, message },
  { selector: `TemplateElement[value.raw=/${pattern}/]`, message },
]);

export default tseslint.config(
  { ignores: ['.angular/**', 'out-tsc/**', 'node_modules/**'] },
  {
    files: ['**/*.ts'],
    extends: [
      js.configs.recommended,
      ...tseslint.configs.recommended,
      ...angular.configs.tsRecommended,
    ],
    processor: angular.processInlineTemplates,
    rules: {
      '@angular-eslint/directive-selector': [
        'error',
        { type: 'attribute', prefix: 'app', style: 'camelCase' },
      ],
      '@angular-eslint/component-selector': [
        'error',
        { type: 'element', prefix: 'app', style: 'kebab-case' },
      ],
      'no-restricted-syntax': ['error', ...styleBans],
    },
  },
  {
    files: ['**/*.html'],
    extends: [...angular.configs.templateRecommended, ...angular.configs.templateAccessibility],
  },
  // The controls of the style guide, also in the inline templates.
  ...helix,
  helixAllow({
    files: ['**/app.ts/*.html'],
    rules: ['helix/no-raw-control'],
    reason: 'The action of the top bar has the class of Helix App for it, layout-topbar-action',
  }),
  helixAllow({
    files: ['**/dashboard/repo-table.ts/*.html', '**/room/control-room.ts/*.html'],
    rules: ['helix/no-raw-control'],
    reason: 'The table is not yet hx-data-table, and the headings that fold a list are buttons of their own',
  }),
);
