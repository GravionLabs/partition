// What no lint rule sees of how the buttons of the app look. Their variants and severities are
// held by the Helix rules of `npm run lint` (lint.spec.ts).
import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { HxButton, HxCard, HxDialog, HxPopover } from '@gravionlabs/helix-ui';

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

// In the dark theme these have the background of a filled secondary button; jsdom does not lay
// that out, so the rule is read and held against what Helix renders.
describe('a secondary button on a card, in a dialog and in a popover', () => {
  @Component({
    imports: [HxButton, HxCard, HxDialog, HxPopover],
    template: `<hx-card><button hx-button severity="secondary">card</button></hx-card>
      <hx-dialog header="d" [visible]="true">
        <button hx-button severity="secondary">dialog</button>
      </hx-dialog>
      <button hx-button type="button" class="opens" (click)="popover.toggle($event)">open</button>
      <hx-popover #popover ariaLabel="p">
        <button hx-button severity="secondary">popover</button>
      </hx-popover>`,
  })
  class Surfaces {}

  it('has a border that shows it', async () => {
    const rule = /([^{}/]+)\{\s*--h-button-secondary-border-color: var\(--h-content-border-color\);/.exec(
      readFileSync(join(app, 'accessibility.css'), 'utf8'),
    );
    expect(rule).not.toBeNull();
    const surfaces = rule![1].trim();

    const fixture = TestBed.createComponent(Surfaces);
    document.body.append(fixture.nativeElement);
    fixture.detectChanges();
    (fixture.nativeElement as HTMLElement).querySelector<HTMLElement>('.opens')!.click();
    fixture.detectChanges();
    await fixture.whenStable();

    const buttons = [...document.querySelectorAll('button.hx-button-secondary')];
    expect(buttons.map((b) => b.textContent)).toEqual(
      expect.arrayContaining(['card', 'dialog', 'popover']),
    );
    for (const button of buttons) {
      expect(button.closest(surfaces), button.textContent!).not.toBeNull();
    }
    fixture.destroy();
    fixture.nativeElement.remove();
  });
});
