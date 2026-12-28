import { TestBed } from '@angular/core/testing';
import { SessionDetails } from './session-details';
import type { Session } from './timeline';

const review: Session = {
  kind: 'session',
  id: 'job-3',
  position: 1,
  time: '2026-12-22T10:13:00Z',
  role: 'review',
  worker: 'mac',
  outcome: 'succeeded',
  verdict: 'changes',
  refused: false,
  summary: 'One thing is missing.',
  tier: 'strong',
  turns: 4,
  models: [{ model: 'claude-large', inputTokens: 10, outputTokens: 2 }],
  tools: 1,
  lastTool: 'Read',
  findings: [{ text: 'The total is wrong.' }],
  review: {
    commit: 'a'.repeat(40),
    findings: [{ text: 'The total is wrong.' }],
    evidence: [
      { criterion: '1 a total', met: true, test: 'TestTotal' },
      { criterion: '2 a page', met: true },
      { criterion: '3 docs', met: false, note: 'Not written.' },
    ],
    notes: [{ text: 'A shorter name.' }],
  },
  others: [],
  step: 'review',
};

async function render(session: Session): Promise<HTMLElement> {
  const fixture = TestBed.createComponent(SessionDetails);
  fixture.componentRef.setInput('session', session);
  fixture.componentRef.setInput('repo', 'acme/shop');
  fixture.componentRef.setInput('now', Date.parse('2026-12-22T11:00:00Z'));
  await fixture.whenStable();
  return fixture.nativeElement as HTMLElement;
}

/** What an entry shows while everything is closed. */
const shown = (element: HTMLElement) => {
  const copy = element.cloneNode(true) as HTMLElement;
  copy.querySelectorAll('details > :not(summary)').forEach((n) => n.remove());
  return [...copy.children].map((c) => c.textContent!.replace(/\s+/g, ' ').trim()).filter(Boolean);
};

const order = (element: HTMLElement) => element.textContent!.replace(/\s+/g, ' ');

describe('SessionDetails', () => {
  it('shows closed its outcome, one line, its summary and Details', async () => {
    const element = await render(review);

    expect(element.querySelector('details.session')!.hasAttribute('open')).toBe(false);
    expect(shown(element)).toEqual([
      'Review on macChanges asked for',
      'cost unknown · 1 finding · 2 of 3 criteria met · 1 note',
      'One thing is missing.',
      'Details',
    ]);
  });

  it('shows open all the rest, in its order', async () => {
    const element = await render(review);
    const details = element.querySelector('details.session')!;

    const text = order(details as HTMLElement);
    const places = [
      'The total is wrong.',
      '3 docs',
      '1 a total',
      'A shorter name.',
      'Reviewed commit aaaaaaa',
      'tier strong · 4 turns · 1 tool call, last Read',
      'claude-large: tokens in 10, out 2',
    ].map((part) => text.indexOf(part));
    expect(places).not.toContain(-1);
    expect(places).toEqual([...places].sort((a, b) => a - b));
  });

  it('shows the evidence of a criterion that is not met, and folds that of a met one', async () => {
    const element = await render(review);

    const [unmet, total, page] = element.querySelectorAll('.criteria > li');
    expect(unmet.querySelector('details')).toBeNull();
    expect(unmet.textContent).toContain('Not written.');
    const folded = total.querySelector('details')!;
    expect(folded.open).toBe(false);
    expect(folded.querySelector('summary')!.textContent).toContain('1 a total');
    expect(folded.querySelector('summary')!.textContent).not.toContain('TestTotal');
    expect(folded.textContent).toContain('TestTotal');
    // Without any evidence there is nothing to open.
    expect(page.querySelector('details')).toBeNull();
  });

  it('opens and closes with its summary, which names the session', async () => {
    const element = await render(review);
    const details = element.querySelector<HTMLDetailsElement>('details.session')!;
    // A summary is a button: the browser clicks it for Enter and Space too.
    const summary = details.querySelector(':scope > summary') as HTMLElement;

    expect(summary.getAttribute('aria-label')).toMatch(/^Details of Review on mac at \d{1,2}:13/);
    summary.click();
    expect(details.open).toBe(true);
    summary.click();
    expect(details.open).toBe(false);
  });

  it('has no Details when there is nothing more to show', async () => {
    const element = await render({
      ...review,
      tier: undefined,
      turns: undefined,
      models: [],
      tools: 0,
      findings: [],
      review: undefined,
    });

    expect(element.querySelector('details')).toBeNull();
  });
});
