import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { BROWSER } from './auth/browser';
import { Drafts } from './data/drafts';
import { StateStore } from './data/state.store';
import { NewVersion } from './new-version';

const state = signal<{ dispatcher_version?: string } | null>(null);
const assign = vi.fn();
let field: HTMLElement;

async function render() {
  state.set(null);
  TestBed.configureTestingModule({
    providers: [
      { provide: StateStore, useValue: { state } },
      { provide: BROWSER, useValue: { href: () => 'https://server/workers?repo=a#top', assign } },
    ],
  });
  const fixture = TestBed.createComponent(NewVersion);
  const element = fixture.nativeElement as HTMLElement;
  const has = async (version?: string) => {
    state.set({ dispatcher_version: version });
    await fixture.whenStable();
  };
  const press = async (label: string) => {
    [...element.querySelectorAll('button')].find((b) => b.textContent!.trim() === label)!.click();
    await fixture.whenStable();
  };
  await fixture.whenStable();
  return { element, has, press };
}

function type(text: string): void {
  (field as HTMLTextAreaElement).value = text;
  field.dispatchEvent(new Event('input', { bubbles: true }));
}

beforeEach(() => {
  field = document.createElement('textarea');
  document.body.append(field);
});

afterEach(() => {
  field.remove();
  assign.mockClear();
});

describe('A new version of the dispatcher', () => {
  it('loads its web app at the page that is open, and not before', async () => {
    const { has } = await render();
    await has('1.0.0');
    await has(undefined);
    await has('1.0.0');
    expect(assign).not.toHaveBeenCalled();
    await has('1.1.0');
    // Without the fragment, with which a browser would only scroll.
    expect(assign.mock.calls).toEqual([['https://server/workers?repo=a']]);
  });

  it('asks before typed text is lost', async () => {
    const { element, has, press } = await render();
    await has('1.0.0');
    type('a long comment');
    await has('1.1.0');
    expect(assign).not.toHaveBeenCalled();
    expect(element.textContent).toContain('The dispatcher has version 1.1.0 now.');

    await press('Not now');
    await has('1.1.0');
    expect(element.textContent!.trim()).toBe('');
    expect(assign).not.toHaveBeenCalled();

    await has('1.2.0');
    await press('Reload the page');
    expect(assign).toHaveBeenCalledTimes(1);
  });

  it('asks while a page keeps a draft that is in no field', async () => {
    const { element, has } = await render();
    await has('1.0.0');
    let unsaved = true;
    TestBed.inject(Drafts).add(() => unsaved);
    await has('1.1.0');
    expect(assign).not.toHaveBeenCalled();
    expect(element.textContent).toContain('The dispatcher has version 1.1.0 now.');

    unsaved = false;
    await has('1.2.0');
    expect(assign).toHaveBeenCalledTimes(1);
  });

  it.each<[string, () => void]>([
    ['was emptied', () => type('')],
    ['is gone', () => field.remove()],
  ])('does not ask for a field that %s', async (_, then) => {
    const { has } = await render();
    await has('1.0.0');
    type('a comment');
    then();
    await has('1.1.0');
    expect(assign).toHaveBeenCalledTimes(1);
  });
});
