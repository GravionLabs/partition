import { TestBed } from '@angular/core/testing';
import type { ReadRefined } from '../data/read-open';
import { filterIssues } from './open-issues';
import { RefinementChanges } from './refinement-changes';

function render(refined: ReadRefined): HTMLElement {
  const fixture = TestBed.createComponent(RefinementChanges);
  fixture.componentRef.setInput('refined', refined);
  fixture.componentRef.setInput('number', 7);
  TestBed.tick();
  return fixture.nativeElement as HTMLElement;
}

const at = '2026-12-20T10:00:00Z';

describe('the changes of a refinement', () => {
  it('shows title and text line by line with their signs, as text', () => {
    const element = render({
      at,
      title_changes: '-Old\n+New',
      body_changes: ' same\n-<b>gone\u200b</b>\n+<img src=x>\u202e',
    });
    const [title, text] = [...element.querySelectorAll('pre')].map((pre) =>
      [...pre.querySelectorAll('span')].map((s) => `${s.className}|${s.textContent}`),
    );
    expect(title).toEqual(['removed|-Old', 'added|+New']);
    expect(text).toEqual([
      '| same',
      'removed|-<b>gone\\u{200B}</b>',
      'added|+<img src=x>\\u{202E}',
    ]);
    expect(element.querySelector('img, b')).toBeNull();
  });

  it('says that nothing changed', () => {
    const element = render({ at });
    expect(element.textContent).toContain('changed nothing');
    expect(element.querySelector('pre')).toBeNull();
  });

  it('names the issue a part was split from', () => {
    const element = render({ at, split_from: 4 });
    expect(element.textContent).toContain('split from #4');
    expect(element.textContent).not.toContain('changed nothing');
  });
});

describe('the filter of the refined issues', () => {
  const issue = (number: number, refined: boolean, label: string) => ({
    number,
    title: `Issue ${number}`,
    labels: [label],
    created_at: at,
    refine: false,
    refined,
  });
  const issues = [issue(1, true, 'a'), issue(2, false, 'a'), issue(3, true, 'b')];

  it('narrows together with the text and the label', () => {
    const numbers = (text: string, label: string) =>
      filterIssues(issues, text, label, true).map((i) => i.number);
    expect(numbers('', '')).toEqual([1, 3]);
    expect(numbers('', 'a')).toEqual([1]);
    expect(numbers('3', '')).toEqual([3]);
  });
});
