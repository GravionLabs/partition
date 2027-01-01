// The Stylelint rules of Helix over the styles of the app (docs/STYLEGUIDE.md, "Accessibility");
// scripts/lint-styles.mjs runs it, also over the inline styles.
import helix, { helixAllow } from '@gravionlabs/helix-lint/stylelint';

export default {
  ...helix,
  overrides: [
    helixAllow({
      files: ['**/app/control-colors.css'],
      rules: ['property-disallowed-list'],
      reason:
        'Helix paints no ring around a focused field, its red is too light as the text of an outlined or a text button, and the borders in its flow graph are hardly to be seen on a dark page: each color has its reason in the file',
    }),
    // The selectors below only place or size a control, or take its browser look away; they give it
    // no color of its own. The colors of a control are checked by the other rules in these files too.
    helixAllow({
      files: [
        '**/app/control-colors.css',
        '**/dashboard/repo-table.ts',
        '**/flows/flow-page.ts',
        '**/grid/grid-heading.ts',
        '**/grid/grid.css',
        '**/intake/open-issues.ts',
        '**/item/item-views.ts',
        '**/items/items-filter.ts',
        '**/pause/pause-styles.ts',
        '**/room/control-room.ts',
        '**/room/figure-help.ts',
        '**/room/partition-update.ts',
        '**/room/update-panel.ts',
        '**/settings/limit-form.ts',
        '**/settings/limits-form.ts',
        '**/settings/prompt-diff.ts',
        '**/settings/repository-add-form.ts',
        '**/settings/setting-form.ts',
        '**/settings/worker-settings.ts',
        '**/settings/worker-tiers.ts',
        '**/settings/workers.ts',
      ],
      rules: ['selector-disallowed-list'],
      reason:
        'These styles place or size a control, or make a heading or a fold look like text; Helix has no input for it',
    }),
  ],
};
