import js from '@eslint/js';
import helix, { helixAllow } from '@gravionlabs/helix-lint/eslint';
import angular from 'angular-eslint';
import tseslint from 'typescript-eslint';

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
    reason: 'The table becomes hx-data-table and the lists that fold follow the guide with #592',
  }),
);
