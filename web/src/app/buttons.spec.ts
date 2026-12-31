// What no lint rule sees of how the buttons of the app look. Their variants and severities are
// held by the Helix rules of `npm run lint` (lint.spec.ts).
import { readdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

// `ng test` runs in web/.
const app = resolve(process.cwd(), 'src/app');

describe('what folds a list or a text', () => {
  const source = (file: string) => readFileSync(join(app, file), 'utf8');

  // jsdom applies no :hover, so the rules are read.
  it('shows on hover that it can be pressed', () => {
    expect(source('room/control-room.ts')).toMatch(/h2 button:hover \{\s*background:/);
    expect(source('room/reason.ts')).toMatch(/summary:hover \{\s*background:/);
  });

  it('has an arrow of the size of its heading', () => {
    expect(source('room/control-room.ts')).not.toMatch(/h2 i \{[^}]*font-size/);
  });
});

// The colors of the borders of controls are those of Helix; the browser test of the demo measures
// their contrast (internal/dispatcher/browser_demo_dialogs_test.go).
describe('the border of a control', () => {
  const styles = readdirSync(app, { recursive: true, encoding: 'utf8' }).filter(
    (file) => /\.(css|ts)$/.test(file) && !file.endsWith('.spec.ts'),
  );

  it('has no color of the app', () => {
    // A token of Helix that paints the border of a control, or the track of one, set by the app.
    const set =
      /--h-(?:border-control|(?:button|form-field|inputtext|textarea|inputnumber|select|multiselect|datepicker|checkbox|radiobutton|toggleswitch|togglebutton|selectbutton|slider)(?:-[a-z]+)*-(?:border-color|track-background|range-background))[a-z-]*\s*['"]?\s*:/;
    expect(styles.length).toBeGreaterThan(20);
    for (const file of styles) {
      expect(readFileSync(join(app, file), 'utf8'), file).not.toMatch(set);
    }
  });
});
