import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { By } from '@angular/platform-browser';
import { Router } from '@angular/router';
import { HxFlow } from '@gravionlabs/helix-flow';
import { HxSelect } from '@gravionlabs/helix-ui';
import { Dispatcher, FakeSession, origin, state } from '../../testing/dispatcher';
import { defaultFlow } from '../../testing/flows';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { flowsEvery } from '../data/flows';
import { Follower } from '../data/follower';
import type { ReadFlows, ReadFlowVersion } from '../data/read';
import { described } from './catalog';
import { Docs } from '../data/docs';
import { graph } from './graph';

const taskFlow: ReadFlowVersion = {
  version: 1,
  steps: [
    { name: 'new', kind: 'start' },
    { name: 'running', kind: 'session', role: 'plan', other_roles: ['refine'] },
    { name: 'done', kind: 'end' },
  ],
  transitions: [
    { from: 'new', to: 'running', cause: 'requested' },
    { from: 'running', to: 'done', cause: 'result' },
  ],
};

const entry = (name: string, ...versions: ReadFlowVersion[]) => ({
  name,
  latest: versions[versions.length - 1].version,
  versions,
});

const answer: ReadFlows = {
  version: 1,
  flows: [
    entry('default', defaultFlow, {
      ...defaultFlow,
      version: 2,
      steps: [...defaultFlow.steps, { name: 'later', kind: 'wait' }],
    }),
    entry('draft', taskFlow),
    entry('plan', taskFlow),
    entry('release', taskFlow),
    entry('tomorrow', taskFlow),
  ],
  routes: [
    {
      repo: 'acme/shop',
      policy: 'careful',
      flow: 'default',
      version: 1,
      steps_off: ['review', 'repair'],
      gates: ['checks-green'],
    },
    {
      label: 'docs',
      policy: 'docs',
      flow: 'draft',
      version: 1,
      steps_off: [],
      gates: [],
    },
    {
      policy: 'standard',
      flow: 'default',
      version: 2,
      steps_off: [],
      gates: [],
    },
    {
      repo: 'acme/app',
      label: 'fast',
      policy: 'fast',
      flow: 'default',
      version: 2,
      steps_off: [],
      gates: [],
    },
  ],
};

let dispatcher: Dispatcher;
let fixture: ComponentFixture<App>;
let element: HTMLElement;

async function settle(ms = 1): Promise<void> {
  for (let i = 0; i < 3; i++) {
    await vi.advanceTimersByTimeAsync(ms);
    TestBed.tick();
  }
}

async function render(path: string): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      {
        provide: BROWSER,
        useValue: { href: () => origin + path, assign: () => undefined },
      },
    ],
  });
  fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  document.body.append(element);
  void TestBed.inject(Router).navigateByUrl(path);
  // The code of the page is loaded on demand, which no number of ticks stands for.
  await vi.waitFor(() =>
    expect(element.querySelector('app-flows-page, app-flow-page')).not.toBeNull(),
  );
  await settle();
  await settle();
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, ' ').trim();
/** The text of the children of an element, which are lines of their own. */
const linesOf = (e: Element) => [...e.children].map(clean).join(' | ');
const all = (selector: string) => [...element.querySelectorAll(selector)];
const part = (name: string) => element.querySelector(`[data-part="${name}"]`)!;
const drawn = () => fixture.debugElement.query(By.directive(HxFlow)).componentInstance as HxFlow;
/** Follows a link of the list, and waits until the code of the page is there. */
async function openFlow(name: string): Promise<void> {
  element.querySelector<HTMLElement>(`[data-flow="${name}"] a`)!.click();
  await vi.waitFor(() => expect(element.querySelector('app-flow-page [data-step]')).not.toBeNull());
  await settle();
}
const chooser = () =>
  fixture.debugElement.query(By.directive(HxSelect)).componentInstance as HxSelect<number>;
const shownSteps = () => all('[data-step] strong').map(clean);

describe('the pages of the flows', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe(): void {}
        unobserve(): void {}
        disconnect(): void {}
      },
    );
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(10, {});
    dispatcher.flows = answer;
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it('lists the flows in groups, each with what it is for', async () => {
    await render('/flows');

    expect(
      all('[data-group]').map((g) => [
        g.getAttribute('data-group'),
        [...g.querySelectorAll('[data-flow]')].map((f) => f.getAttribute('data-flow')),
      ]),
    ).toEqual([
      ['issues', ['default', 'draft']],
      ['tasks', ['plan']],
      ['release', ['release']],
      ['other', ['tomorrow']],
    ]);
    for (const row of all('[data-flow]')) {
      const name = row.getAttribute('data-flow')!;
      expect(clean(row.querySelector('p')!)).toBe(described(name).purpose);
      expect(row.querySelector('a')!.getAttribute('href')).toBe(`/flows/${name}`);
    }
    expect(clean(element.querySelector('app-flows-page')!)).toContain('Flows that deliver issues');
  });

  it('opens a flow from the list at its latest version', async () => {
    await render('/flows');
    await openFlow('default');

    expect(TestBed.inject(Router).url).toBe('/flows/default');
    expect(chooser().value()).toBe(2);
    expect(shownSteps()).toContain('later');
    expect(drawn().label()).toBe('Flow default, version 2');
    expect(
      drawn()
        .nodes()
        .map((n) => n.id),
    ).toContain('implement');
  });

  it('shows the version of the address, and the one that is chosen', async () => {
    await render('/flows/default/1');

    expect(chooser().value()).toBe(1);
    expect(shownSteps()).not.toContain('later');
    expect(chooser().options()).toEqual([
      { value: 2, label: '2 (latest)' },
      { value: 1, label: '1' },
    ]);
    const page = element.querySelector('app-flow-page');

    chooser().value.set(2);
    await settle();

    expect(TestBed.inject(Router).url).toBe('/flows/default/2');
    expect(shownSteps()).toContain('later');
    // The page stays, and with it what it has read.
    expect(element.querySelector('app-flow-page')).toBe(page);
  });

  it('keeps the repository filter of the address', async () => {
    await render('/flows?repo=acme%2Fshop');
    await openFlow('default');

    expect(TestBed.inject(Router).url).toBe('/flows/default?repo=acme%2Fshop');
    chooser().value.set(1);
    await settle();
    expect(TestBed.inject(Router).url).toBe('/flows/default/1?repo=acme%2Fshop');
  });

  it('says the steps, roles and transitions as text and marks what may be switched off', async () => {
    await render('/flows/default/1');

    const step = (name: string) => clean(element.querySelector(`[data-step="${name}"]`)!);
    expect(shownSteps()).toEqual(defaultFlow.steps.map((s) => s.name));
    expect(step('review')).toBe('review · a session of the role review A policy may switch it off');
    expect(step('repair')).toContain('A policy may switch it off');
    expect(step('fix')).toBe('fix · a session of the role fix');
    const ways = [...part('transitions').querySelectorAll('li')].map(linesOf);
    expect(ways).toHaveLength(defaultFlow.transitions.length);
    expect(ways).toContain('new → implement | new to implement');
    expect(ways).toContain('every step → handover | * to handover');
    const folded = part('transitions').querySelector('hx-panel')!;
    const disturbances = defaultFlow.transitions.filter((t) => t.disturbance);
    expect(clean(folded)).toContain(`Disturbances (${disturbances.length})`);
    expect(folded.querySelectorAll('li')).toHaveLength(disturbances.length);
    const notes = Object.fromEntries(
      drawn()
        .nodes()
        .map((n) => [n.id, n.note]),
    );
    expect(notes['review']).toBe('optional');
    expect(notes['repair']).toBe('optional');
    expect(notes['fix']).toBeUndefined();
  });

  it('names every role a step may get', async () => {
    await render('/flows/plan');

    expect(clean(element.querySelector('[data-step="running"]')!)).toBe(
      'running · a session of the role plan or refine',
    );
  });

  it('draws the disturbances when asked to', async () => {
    await render('/flows/default/1');
    const nodes = () =>
      drawn()
        .nodes()
        .map((n) => n.id);
    expect(nodes()).not.toContain('closed');

    element.querySelector<HTMLInputElement>('app-flow-page input[role="switch"]')!.click();
    await settle();

    expect(nodes()).toContain('closed');
    expect(nodes()).toHaveLength(defaultFlow.steps.length);
  });

  it('names the routes to the flow with policy, steps off and gates', async () => {
    await render('/flows/default');

    const routes = [...part('routes').querySelectorAll('.route')].map(linesOf);
    expect(routes).toEqual([
      'Repository acme/shop | Policy careful · new items start on version 1 | Steps switched off: review, repair | Additional gates: checks-green',
      'Default route: every other issue | Policy standard · new items start on version 2 | Steps switched off: none | Additional gates: none',
      'acme/app, label fast | Policy fast · new items start on version 2 | Steps switched off: none | Additional gates: none',
    ]);
    expect(part('routes').querySelector('a')!.getAttribute('href')).toBe('/flows/default/1');
  });

  it('names the label of a route, and says when none leads to a flow', async () => {
    await render('/flows/draft');
    expect(clean(part('routes').querySelector('.route')!)).toContain('Label docs');

    await TestBed.inject(Router).navigateByUrl('/flows/plan');
    await settle();
    expect(clean(part('routes'))).toContain('No route leads to a task flow');

    await TestBed.inject(Router).navigateByUrl('/flows/release');
    await settle();
    expect(clean(part('routes'))).toContain('a release is requested for a repository');

    await TestBed.inject(Router).navigateByUrl('/flows/tomorrow');
    await settle();
    expect(clean(part('routes'))).toContain('No route you may see leads to this flow.');
  });

  it.each(['/flows', '/flows/default'])(
    'says on %s where flows are changed, and writes nothing',
    async (path) => {
      await render(path);
      TestBed.inject(Docs).set('https://docs.example/p');
      await settle();

      const note = element.querySelector('app-changed-in')!;
      expect(clean(note)).toContain('Flows are changed in partition.yaml');
      expect(note.querySelector('a')!.getAttribute('href')).toBe(
        'https://docs.example/p/configuration',
      );
      expect(dispatcher.requests.filter((r) => r.init?.method === 'POST')).toEqual([]);
    },
  );

  it('says that there is no such flow or version', async () => {
    await render('/flows/nothing');
    expect(clean(element.querySelector('app-flow-page [role="alert"]')!)).toBe(
      'There is no flow nothing.',
    );

    await TestBed.inject(Router).navigateByUrl('/flows/default/9');
    await settle();
    expect(clean(element.querySelector('app-flow-page [role="alert"]')!)).toBe(
      'There is no version 9 of this flow.',
    );
    expect(element.querySelector('app-flow-page hx-flow')).toBeNull();
  });

  it.each(['/flows', '/flows/default'])(
    'says on %s that the flows cannot be read, and keeps what was read',
    async (path) => {
      dispatcher.flows = undefined;
      await render(path);
      const alert = () => all('[role="alert"]').map(clean);
      expect(alert()).toContain('The flows cannot be read.');
      expect(element.textContent).not.toContain('There is no flow');

      dispatcher.flows = answer;
      await vi.advanceTimersByTimeAsync(flowsEvery);
      await settle();
      expect(alert()).not.toContain('The flows cannot be read.');

      dispatcher.flows = undefined;
      await vi.advanceTimersByTimeAsync(flowsEvery);
      await settle();
      expect(alert()).toContain('The flows cannot be read.');
      expect(element.textContent).toContain('default');
      expect(element.querySelector('[data-flow], [data-step]')).not.toBeNull();
    },
  );

  it('says that the dispatcher has no flow', async () => {
    dispatcher.flows = { version: 1, flows: [], routes: [] };
    await render('/flows');

    expect(element.querySelector('app-flows-page hx-empty-state')).not.toBeNull();
  });
});

describe('the drawing of a flow', () => {
  const ids = (all?: boolean) => graph(defaultFlow, all).nodes.map((n) => n.id);
  const ways = (all?: boolean) =>
    graph(defaultFlow, all).connections.map((c) => `${c.from}>${c.to}`);

  it('has the normal way and the optional steps with their ways', () => {
    expect(ids()).toContain('repair');
    expect(ids()).not.toContain('closed');
    expect(ways()).toContain('fix>repair');
    expect(ways()).toContain('repair>merge');
    expect(ways()).not.toContain('merge>fix');
    expect(ways()).not.toContain('handover>closed');
  });

  it('has with all every step and way, each way once', () => {
    expect(ids(true)).toHaveLength(defaultFlow.steps.length);
    expect(ways(true)).toContain('handover>closed');
    expect(ways(true)).toContain('merge>handover');
    expect(new Set(ways(true)).size).toBe(ways(true).length);
  });
});
