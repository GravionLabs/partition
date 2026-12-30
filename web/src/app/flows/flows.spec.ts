import { Location } from '@angular/common';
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
import { graph, marked } from './graph';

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
    },
    {
      label: 'docs',
      policy: 'docs',
      flow: 'draft',
      version: 1,
    },
    {
      policy: 'standard',
      flow: 'default',
      version: 2,
    },
    {
      repo: 'acme/app',
      label: 'fast',
      policy: 'fast',
      flow: 'default',
      version: 2,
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
  // The router hears of the back button of the browser.
  TestBed.inject(Router).setUpLocationChangeListener();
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
const one = <T extends HTMLElement = HTMLElement>(selector: string) =>
  element.querySelector<T>(selector)!;
const all = (selector: string) => [...element.querySelectorAll(selector)];
const part = (name: string) => element.querySelector(`[data-part="${name}"]`)!;
const drawn = () => fixture.debugElement.query(By.directive(HxFlow)).componentInstance as HxFlow;
/** Follows a link of the list, and waits until the code of the page is there. */
async function openFlow(name: string): Promise<void> {
  element.querySelector<HTMLElement>(`[data-flow="${name}"] a`)!.click();
  await vi.waitFor(() => expect(element.querySelector('app-flow-page [data-step]')).not.toBeNull());
  await settle();
}
/** The select of the version; the page also has the filter of the repository. */
const chooser = () =>
  fixture.debugElement.query(By.css('.controls hx-select')).componentInstance as HxSelect<number>;
const shownSteps = () => all('[data-step] strong').map(clean);

function setUp(): void {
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
}

function tearDown(): void {
  TestBed.inject(Follower).stop();
  element.remove();
  vi.unstubAllGlobals();
  vi.useRealTimers();
}

describe('the pages of the flows', () => {
  beforeEach(() => setUp());
  afterEach(() => tearDown());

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

  it('says the steps, roles and transitions as text', async () => {
    await render('/flows/default/1');

    const step = (name: string) => clean(element.querySelector(`[data-step="${name}"]`)!);
    expect(shownSteps()).toEqual(defaultFlow.steps.map((s) => s.name));
    expect(step('review')).toBe('review · a session of the role review');
    expect(step('fix')).toBe('fix · a session of the role fix');
    const ways = [...part('transitions').querySelectorAll('li')].map(clean);
    expect(ways).toHaveLength(defaultFlow.transitions.length);
    expect(ways).toContain('new → implement new to implement');
    expect(ways).toContain('every step → handover * to handover');
    const folded = part('transitions').querySelector('hx-panel')!;
    const disturbances = defaultFlow.transitions.filter((t) => t.disturbance);
    expect(clean(folded)).toContain(`Disturbances (${disturbances.length})`);
    expect(folded.querySelectorAll('li')).toHaveLength(disturbances.length);
  });

  it('tells the kind of each step by color, icon and word, and shows no state', async () => {
    await render('/flows/default/1');

    const node = (id: string) =>
      element.querySelector(`app-flow-page .hx-flow-node[data-node-id="${id}"]`)!;
    for (const [id, tone, kind, icon] of [
      ['new', 'neutral', 'start', 'pi-play'],
      ['implement', 'blue', 'session', 'pi-code'],
      ['merge', 'violet', 'merge', 'pi-code-branch'],
      ['handover', 'orange', 'person', 'pi-user'],
      ['merged', 'teal', 'end', 'pi-flag'],
    ]) {
      expect(node(id).getAttribute('data-tone')).toBe(tone);
      expect(clean(node(id).querySelector('.hx-flow-kind')!)).toBe(kind);
      expect(node(id).querySelector(`.hx-flow-icon .${icon}`)).not.toBeNull();
    }
    expect(node('new').getAttribute('data-shape')).toBe('start');
    expect(node('merged').getAttribute('data-shape')).toBe('end');

    // Neither seen nor said to a screen reader.
    const graph = element.querySelector('app-flow-page hx-flow')!;
    expect(graph.textContent).not.toMatch(/\bopen\b|○/);
    expect(graph.querySelector('[data-state], .hx-flow-badge')).toBeNull();
    for (const named of graph.querySelectorAll('[aria-label]')) {
      expect(named.getAttribute('aria-label')).not.toMatch(/\bopen\b/);
    }
    // The main way is told by its width, which data-main stands for, and has no other.
    const main = [...graph.querySelectorAll('.hx-flow-connection[data-main]')].map((c) =>
      c.getAttribute('aria-label'),
    );
    expect(main.sort()).toEqual([
      'implement to review',
      'merge to merged',
      'new to implement',
      'review to merge',
    ]);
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

  it('names the routes to the flow with their policy', async () => {
    await render('/flows/default');

    const routes = [...part('routes').querySelectorAll('.route')].map(linesOf);
    expect(routes).toEqual([
      'Repository acme/shop | Policy careful · new items start on version 1',
      'Default route: every other issue | Policy standard · new items start on version 2',
      'acme/app, label fast | Policy fast · new items start on version 2',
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
    expect(chooser().options()).toHaveLength(2);

    chooser().value.set(1);
    await settle();
    expect(TestBed.inject(Router).url).toBe('/flows/default/1');
    expect(element.querySelector('app-flow-page hx-flow')).not.toBeNull();
  });

  it('says what the flow is for beside its name, also where it has no description', async () => {
    const beside = () => linesOf(one('app-flow-page hx-page-header .hx-page-header-text'));
    await render('/flows/default');
    expect(beside()).toBe(`default | ${described('default').purpose}`);
    expect(element.querySelector('app-flow-page > p')).toBeNull();

    await TestBed.inject(Router).navigateByUrl('/flows/tomorrow/9');
    await settle();
    expect(beside()).toBe('tomorrow | This version of the app has no description of this flow.');
    expect(chooser().options()).toHaveLength(1);
  });

  it('has the controls in the frame of the diagram, before it in the order of Tab', async () => {
    await render('/flows/default/1');
    const controls = one('app-flow-page .graph app-flow-controls');

    expect([...controls.querySelectorAll('label')].map(clean)).toEqual([
      'Version',
      'Draw all disturbances',
      'Show items',
    ]);
    expect(element.querySelectorAll('app-flow-controls')).toHaveLength(1);
    expect(
      controls.compareDocumentPosition(one('app-flow-page hx-flow')) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(element.querySelector('app-flow-page hx-flow app-flow-controls')).toBeNull();
  });

  it('chooses nothing and does not fit the view when a switch of the diagram is used', async () => {
    await render('/flows/default/1?step=review');
    const fit = vi.spyOn(drawn(), 'fit');
    const steps = drawn().nodes().length;

    one('app-flow-controls label:nth-of-type(1) input').click();
    await settle();

    expect(drawn().nodes().length).toBeGreaterThan(steps);
    expect(TestBed.inject(Router).url).toBe('/flows/default/1?step=review');
    expect(fit).not.toHaveBeenCalled();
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

describe('the panel of a flow', () => {
  beforeEach(() => setUp());
  afterEach(() => tearDown());

  const router = () => TestBed.inject(Router);
  const row = (...key: string[]) => one(`app-flow-panel [data-key='${JSON.stringify(key)}']`);
  const heading = () => one('app-flow-panel h2');
  const facts = (of: string) =>
    [...one(`[data-part="${of}"] > dl`).querySelectorAll('dt, dd')].map(clean);
  const waysOf = (side: 'in' | 'out') => all(`[data-part="${side}"] li`).map(clean);
  const lists = () => element.querySelector('[data-part="steps"]') !== null;

  /** The back button of the browser, which the history answers later. */
  async function back(to: string): Promise<void> {
    TestBed.inject(Location).back();
    await vi.waitFor(() => expect(router().url).toBe(to));
    await settle();
    await settle();
  }

  async function click(target: HTMLElement): Promise<void> {
    target.click();
    await settle();
    await settle();
  }

  async function goBack(): Promise<void> {
    await click(one('app-flow-panel .back'));
  }

  it('lists the steps, the transitions with the disturbances apart, and the routes', async () => {
    await render('/flows/default/1');

    const panel = one('aside#flow-panel');
    expect([...panel.querySelectorAll('h2')].map(clean)).toEqual([
      'Steps',
      'Transitions',
      'Routes to this flow',
    ]);
    const folded = panel.querySelector('hx-panel')!;
    const normal = defaultFlow.transitions.filter((t) => !t.disturbance);
    expect(panel.querySelectorAll('[data-part="transitions"] li')).toHaveLength(
      defaultFlow.transitions.length,
    );
    expect(folded.querySelectorAll('li')).toHaveLength(
      defaultFlow.transitions.length - normal.length,
    );
  });

  it('opens the properties of the step a click in the graph chose', async () => {
    await render('/flows/default/1');

    drawn().nodeChosen.emit({ id: 'review', label: 'review', state: 'open' });
    await settle();
    await settle();

    expect(router().url).toBe('/flows/default/1?step=review');
    expect(clean(heading())).toBe('review');
    expect(document.activeElement).toBe(heading());
    expect(facts('step')).toEqual(['Kind', 'a session', 'Roles', 'review']);
    expect(waysOf('in')).toEqual([
      'implement → review implement to review',
      'fix → review fix to review',
    ]);
    // A way from every step leaves this one too.
    expect(waysOf('out')).toEqual([
      'review → merge review to merge',
      'review → fix review to fix',
      'every step → handover * to handover',
    ]);
    expect(lists()).toBe(false);
  });

  it('says that a step has no role and no way in', async () => {
    await render('/flows/default/1?step=new');

    expect(facts('step').slice(2)).toEqual(['Roles', 'none']);
    expect(linesOf(one('[data-part="in"]'))).toBe('Ways in | None.');
  });

  it('opens the same properties from a row of the steps, and leads back to it', async () => {
    await render('/flows/default/1');

    await click(row('repair'));
    expect(router().url).toBe('/flows/default/1?step=repair');
    expect(clean(heading())).toBe('repair');

    await goBack();
    expect(router().url).toBe('/flows/default/1');
    expect(lists()).toBe(true);
    expect(row('repair').getAttribute('aria-current')).toBe('true');
    expect(row('review').getAttribute('aria-current')).toBeNull();
    expect(document.activeElement).toBe(row('repair'));
  });

  it('opens the properties of a transition from its row and from a way of a step', async () => {
    await render('/flows/default/1');
    const transition = (from: string, to: string, disturbance: string) => [
      'From',
      from,
      'To',
      to,
      'Cause',
      `${from === 'every step' ? '*' : from} to ${to}`,
      'Disturbance',
      disturbance,
    ];
    const shown = () => [...one('[data-part="transition"]').querySelectorAll('dt, dd')].map(clean);

    await click(row('new', 'implement'));
    expect(router().url).toBe('/flows/default/1?from=new&to=implement');
    expect(clean(heading())).toBe('new → implement');
    expect(shown()).toEqual(transition('new', 'implement', 'No'));

    await goBack();
    expect(document.activeElement).toBe(row('new', 'implement'));

    await click(row('fix'));
    await click(one('[data-part="out"] li:last-child a'));
    expect(router().url).toBe('/flows/default/1?from=*&to=handover');
    expect(shown()).toEqual(transition('every step', 'handover', 'Yes'));
    expect(document.activeElement).toBe(heading());

    await click(one('app-flow-panel .back'));
    await click(row('fix'));
    await click(one('[data-part="in"] li a'));
    expect(shown()).toEqual(transition('review', 'fix', 'No'));
  });

  it('shows the row of a disturbance when it leads back to it', async () => {
    await render('/flows/default/1?from=merge&to=fix');

    await goBack();

    const folded = one('hx-panel button');
    expect(folded.getAttribute('aria-expanded')).toBe('true');
    expect(row('merge', 'fix').getAttribute('aria-current')).toBe('true');
    expect(document.activeElement).toBe(row('merge', 'fix'));
  });

  it('lists each cause of two transitions between the same steps', async () => {
    dispatcher.flows = {
      ...answer,
      flows: [
        entry('default', {
          ...defaultFlow,
          transitions: [
            ...defaultFlow.transitions,
            {
              from: 'merge',
              to: 'fix',
              cause: 'a red base',
              disturbance: true,
            },
          ],
        }),
      ],
    };
    await render('/flows/default');

    expect(all(`[data-key='["merge","fix"]']`)).toHaveLength(1);
    await click(row('merge', 'fix'));
    expect(all('[data-part="transition"] li dd').map(clean)).toEqual([
      'merge to fix',
      'Yes',
      'a red base',
      'Yes',
    ]);
  });

  it('goes back with the history of the browser', async () => {
    await render('/flows/default/1');
    await click(row('review'));

    await back('/flows/default/1');
    expect(lists()).toBe(true);
    expect(document.activeElement).toBe(row('review'));
  });

  it.each([
    '?step=nothing',
    '?from=new&to=merge',
    '?from=new',
    // A step of the latest version that this one does not have.
    '?step=later',
  ])('shows the lists for the choice %s, which the version does not have', async (query) => {
    await render(`/flows/default/1${query}`);

    expect(lists()).toBe(true);
    expect(element.querySelector('app-flow-panel .back')).toBeNull();
  });

  it('keeps the choice between versions, and the repository filter with it', async () => {
    await render('/flows/default?repo=acme%2Fshop&step=later');
    expect(clean(heading())).toBe('later');

    chooser().value.set(1);
    await settle();

    expect(router().url).toBe('/flows/default/1?repo=acme%2Fshop&step=later');
    expect(lists()).toBe(true);
  });

  it.each(['/flows', '/items', '/board'])('drops the choice on the way to %s', async (path) => {
    await render('/flows/default?repo=acme%2Fshop&from=new&to=implement');

    await router().navigateByUrl(`${path}?repo=acme%2Fshop&from=new&to=implement&step=review`);
    await settle();

    expect(router().url).toBe(`${path}?repo=acme%2Fshop`);
  });

  it('does not take the step filter of the items to a flow', async () => {
    await render('/flows');
    await router().navigateByUrl('/items?step=merged');
    await settle();

    await router().navigateByUrl('/flows/default?step=merged');
    await settle();
    expect(router().url).toBe('/flows/default');

    // Back and forward take the addresses as they were.
    await back('/items?step=merged');
  });

  it('closes and opens the panel, and fits the graph to the new width', async () => {
    await render('/flows/default/1');
    const fit = vi.spyOn(drawn(), 'fit');
    const toggle = () => one<HTMLButtonElement>('button[aria-controls="flow-panel"]');
    const panel = () => one('aside#flow-panel');
    const icon = () => toggle().querySelector('i')!.classList;
    expect(panel().hidden).toBe(false);
    expect(toggle().getAttribute('aria-expanded')).toBe('true');
    expect(toggle().getAttribute('aria-label')).toBe('Hide panel');
    expect(icon()).toContain('pi-angle-right');
    // Beside the panel, not in what is hidden or scrolls.
    expect(panel().contains(toggle())).toBe(false);
    expect(panel().previousElementSibling).toBe(toggle());

    const button = toggle();
    button.focus();
    await click(button);
    expect(panel().hidden).toBe(true);
    expect(toggle().getAttribute('aria-expanded')).toBe('false');
    expect(toggle().getAttribute('aria-label')).toBe('Show panel');
    expect(icon()).toContain('pi-angle-left');
    expect(toggle()).toBe(button);
    expect(document.activeElement).toBe(button);
    expect(fit).toHaveBeenCalledTimes(1);

    await click(toggle());
    expect(document.activeElement).toBe(button);
    expect(panel().hidden).toBe(false);
    expect(fit).toHaveBeenCalledTimes(2);
  });

  it('opens the closed panel for a step of the graph, also the one that was chosen', async () => {
    await render('/flows/default/1');
    const toggle = () => one<HTMLButtonElement>('button[aria-controls="flow-panel"]');
    const choose = async () => {
      drawn().nodeChosen.emit({ id: 'review', label: 'review', state: 'open' });
      await settle();
      await settle();
    };

    for (let i = 0; i < 2; i++) {
      await click(toggle());
      expect(one('aside#flow-panel').hidden).toBe(true);
      await choose();
      expect(one('aside#flow-panel').hidden).toBe(false);
      expect(clean(heading())).toBe('review');
    }
  });

  const line = (from: string, to: string) =>
    one(
      `app-flow-page .hx-flow-connection:is([aria-label="${from} to ${to}"], [aria-label^="${from} to ${to},"])`,
    );
  const viewport = () => one('app-flow-page .hx-flow-viewport');
  /** What the graph marks: the steps by name, the lines by their ends. */
  const marks = () => [
    ...all('app-flow-page .hx-flow-node[aria-current="true"]').map((n) =>
      n.getAttribute('data-node-id'),
    ),
    ...all('app-flow-page .hx-flow-connection')
      .filter(
        (c) =>
          c.getAttribute('aria-current') === 'true' ||
          c.getAttribute('aria-label')!.endsWith(', chosen'),
      )
      .map((c) => c.getAttribute('aria-label')!.split(',')[0]),
  ];
  const causes = () =>
    all('[data-part="transition"] li').map((li) =>
      [...li.querySelectorAll('dt, dd')].map(clean).join(' '),
    );
  async function press(target: HTMLElement, key: string): Promise<void> {
    target.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
    await settle();
    await settle();
  }

  it.each(['click', 'Enter'])('opens the transition of a line by %s', async (by) => {
    await render('/flows/default/1');

    const target = line('new', 'implement');
    expect(target.getAttribute('tabindex')).toBe('0');
    await (by === 'click' ? click(target) : press(target, by));

    expect(router().url).toBe('/flows/default/1?from=new&to=implement');
    expect(clean(heading())).toBe('new → implement');
    expect(document.activeElement).toBe(heading());
    expect(causes()).toEqual(['Cause new to implement Disturbance No']);
    expect(marks()).toEqual(['new to implement']);
    await goBack();
    expect(document.activeElement).toBe(row('new', 'implement'));
  });

  it('opens the closed panel for a line', async () => {
    await render('/flows/default/1');
    await click(one('button[aria-controls="flow-panel"]'));

    await click(line('new', 'implement'));

    expect(one('aside#flow-panel').hidden).toBe(false);
  });

  it('opens the way from every step for a line that stands for it alone', async () => {
    await render('/flows/default/1');

    // The step repair is off the normal way: its way to handover is drawn.
    await click(line('repair', 'handover'));

    expect(router().url).toBe('/flows/default/1?from=repair&to=handover');
    expect(clean(heading())).toBe('every step → handover');
    expect(causes()).toEqual(['Cause * to handover Disturbance Yes']);
    expect(marks()).toEqual(['repair to handover']);
    await goBack();
    expect(row('*', 'handover').getAttribute('aria-current')).toBe('true');
    expect(document.activeElement).toBe(row('*', 'handover'));
  });

  it('shows each cause of a line, also the one from every step', async () => {
    dispatcher.flows = {
      ...answer,
      flows: [
        entry('default', {
          ...defaultFlow,
          transitions: [
            {
              from: 'repair',
              to: 'handover',
              cause: 'a person decides',
              disturbance: true,
            },
            ...defaultFlow.transitions,
          ],
        }),
      ],
    };
    await render('/flows/default/1');

    await click(line('repair', 'handover'));

    expect(clean(heading())).toBe('repair → handover');
    expect(causes()).toEqual([
      'Cause a person decides Disturbance Yes',
      'From every step Cause * to handover Disturbance Yes',
    ]);
    expect(marks()).toEqual(['repair to handover']);
  });

  it.each([
    ['?step=review', ['review']],
    ['?from=new&to=implement', ['new to implement']],
    ['?from=*&to=handover', ['repair to handover']],
  ])('marks in the graph the choice %s of the address', async (query, expected) => {
    await render(`/flows/default/1${query}`);

    expect(marks()).toEqual(expected);
  });

  it('marks what is chosen in the list, and nothing once it is closed', async () => {
    await render('/flows/default/1');
    expect(marks()).toEqual([]);

    await click(row('repair'));
    expect(marks()).toEqual(['repair']);
    await goBack();
    expect(marks()).toEqual([]);
    await click(row('fix', 'review'));
    expect(marks()).toEqual(['fix to review']);
  });

  it('marks every line of a way from every step', async () => {
    await render('/flows/default/1?from=*&to=handover');
    one('app-flow-page input[role="switch"]').click();
    await settle();

    const from = defaultFlow.steps.filter((s) => s.kind !== 'end' && s.name !== 'handover');
    expect(marks().sort()).toEqual(from.map((s) => `${s.name} to handover`).sort());
  });

  it.each(['?from=merge&to=fix', '?step=closed'])(
    'opens %s, which the graph does not draw, and marks nothing',
    async (query) => {
      await render(`/flows/default/1${query}`);

      expect(element.querySelector('app-flow-panel .back')).not.toBeNull();
      expect(marks()).toEqual([]);
    },
  );

  it.each(['click', 'Escape'])('goes to the lists by %s on the background', async (by) => {
    await render('/flows/default/1?step=review');

    await (by === 'click' ? click(viewport()) : press(viewport(), by));

    expect(router().url).toBe('/flows/default/1');
    expect(lists()).toBe(true);
    expect(marks()).toEqual([]);
  });

  it('chooses nothing by a drag', async () => {
    await render('/flows/default/1?step=review');
    const drag = async (target: HTMLElement) => {
      const at = (type: string, clientX: number) =>
        target.dispatchEvent(new MouseEvent(type, { clientX, bubbles: true, detail: 1 }));
      at('pointerdown', 0);
      at('pointermove', 50);
      at('click', 50);
      await settle();
      await settle();
    };

    await drag(viewport());
    await drag(line('new', 'implement'));

    expect(router().url).toBe('/flows/default/1?step=review');
  });

  it('keeps the routes for a version that does not exist', async () => {
    await render('/flows/default/9');

    expect(all('[data-part="routes"] .route')).toHaveLength(3);
    expect(element.querySelector('aside#flow-panel')).toBeNull();
  });
});

describe('the drawing of a flow', () => {
  it('marks no line for a way from every step that it does not draw', () => {
    const flow: ReadFlowVersion = {
      ...taskFlow,
      transitions: [
        ...taskFlow.transitions,
        { from: '*', to: 'done', cause: 'cancelled', disturbance: true },
      ],
    };
    const drawn = graph(flow);

    expect(marked(flow, drawn, { from: '*', to: 'done' })).toEqual({
      connections: drawn.connections,
      chosen: null,
    });
  });

  const ids = (all?: boolean) => graph(defaultFlow, all).nodes.map((n) => n.id);
  const ways = (all?: boolean) =>
    graph(defaultFlow, all).connections.map((c) => `${c.from}>${c.to}`);

  it('has the normal way and the sessions off it with their ways', () => {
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
