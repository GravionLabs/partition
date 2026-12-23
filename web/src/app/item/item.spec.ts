import { TestBed } from '@angular/core/testing';
import { Router } from '@angular/router';
import { Dispatcher, FakeSession, item, origin, state } from '../../testing/dispatcher';
import { findings, recorded } from '../../testing/item-events';
import { App } from '../app';
import { appConfig } from '../app.config';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadEvent } from '../data/read';
import { retryAfter } from './item-events';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(path = '/items/acme/shop/42'): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      { provide: BROWSER, useValue: { href: () => origin + path, assign: () => undefined } },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  void TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const part = (events: ReadEvent[], position: number, more = false) =>
  Dispatcher.answer({ version: 1, repo: 'acme/shop', number: 42, events, position, more });

const page = () => element.querySelector('app-item')!.textContent!.replace(/\s+/g, ' ');
const entries = () =>
  [...element.querySelectorAll('[data-entry]')].map((e) => e.getAttribute('data-entry'));

const merged = () => ({
  ...item(42, 'review'),
  title: 'Add a <basket>',
  pull: 57,
  sessions_used: 2,
  budget: 5,
});

describe('ItemPage', () => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse('2026-12-22T11:00:00Z') });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    dispatcher = new Dispatcher();
    dispatcher.snapshot = state(16, { items: [merged()] });
    dispatcher.itemParts = { 0: part(recorded.slice(0, 7), 7, true), 7: part(recorded.slice(7), 16) };
    dispatcher.findings = findings;
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    vi.useRealTimers();
  });

  it('shows what the item is, its steps, links and all parts of its past', async () => {
    await render();

    expect(element.querySelector('helix-page-header h1')!.textContent).toContain('Add a <basket>');
    expect(page()).toContain('step review');
    expect(page()).toContain('2 of 5 sessions used');
    expect(page()).toContain('flow default v1');
    expect(element.querySelector('[aria-current="step"]')!.textContent!.trim()).toBe('review');
    const links = [...element.querySelectorAll('app-item a')].map((a) => a.getAttribute('href'));
    expect(links).toContain('https://github.com/acme/shop/issues/42');
    expect(links).toContain('https://github.com/acme/shop/pull/57');
    expect(entries()).toEqual([
      'job-4',
      'event-12',
      'job-3',
      'job-2',
      'job-1',
      'event-2',
      'event-1',
    ]);
    expect(page()).toContain('Implement on mac, succeeded');
    expect(page()).toContain('8 min · $1.23 · pull request #57 · 2 tool calls, last Edit');
    expect(page()).toContain('Review on server, lost its lease');
    expect(page()).toContain('Fix on mac, cancelled');
    expect(page()).toContain('item.something_new');
    expect(page()).toContain('basket.go:27');
  });

  it('shows text from GitHub and from sessions as text, never as markup', async () => {
    const hostile = recorded.map((e) =>
      e.type === 'job.result' ? { ...e, data: { ...e.data, summary: '<img src=x>' } } : e,
    );
    dispatcher.itemParts = { 0: part(hostile, 16) };
    dispatcher.snapshot = state(16, {
      items: [{ ...merged(), step: 'handover', handover_reason: '<i>red</i>' }],
    });
    await render();

    expect(page()).toContain('<img src=x>');
    expect(page()).toContain('<b>discount</b>');
    expect(page()).toContain('Needs you. <i>red</i>');
    expect(element.querySelector('app-item img, app-item b, app-item i')).toBeNull();
    expect(element.querySelector('app-item .steps')).toBeNull();
  });

  it('grows a running session live, and shows nothing twice', async () => {
    dispatcher.itemParts = { 0: part(recorded.slice(0, 5), 5) };
    dispatcher.snapshot = state(5, { items: [merged()] });
    await render();
    expect(page()).toContain('Implement on mac, running now');
    expect(page()).toContain('1 tool call, last Bash');

    // One it has, one new one, and one of another item.
    dispatcher.stream.send(recorded[4], recorded[5], {
      ...recorded[6],
      position: 7,
      item: { repo: 'acme/shop', number: 1 },
    });
    await settle();
    expect(page()).toContain('2 tool calls, last Edit');
    expect(page()).toContain('running now');
    expect(entries()).toEqual(['job-1', 'event-2', 'event-1']);

    dispatcher.stream.send({ ...recorded[6], position: 8 });
    await settle();
    expect(page()).toContain('Implement on mac, succeeded');
  });

  it('says the same for an item that does not exist and one of another', async () => {
    dispatcher.itemParts = {};
    dispatcher.snapshot = state(16);
    await render('/items/acme/shop/99');

    expect(page()).toContain('There is no item at this address, or you may not see it.');
    expect(element.querySelector('app-item [data-entry]')).toBeNull();
  });

  it.each(['abc', '0'])('has no item for the number %s and stops asking', async (number) => {
    dispatcher.snapshot = state(16);
    await render(`/items/acme/shop/${number}`);
    expect(page()).toContain('There is no item at this address, or you may not see it.');

    const asked = () =>
      dispatcher.requests.filter((r) => /item-events|findings/.test(r.url.pathname)).length;
    const before = asked();
    await settle(3 * retryAfter);
    expect(asked()).toBe(before);
  });

  it('asks again for a part it could not read', async () => {
    dispatcher.itemParts = { 0: new TypeError('offline') };
    await render();
    expect(page()).toContain('Reading what happened');

    dispatcher.itemParts = { 0: part(recorded, 16) };
    await settle(retryAfter);

    expect(entries()).toContain('job-1');
  });

  it('opens from a row of the control room', async () => {
    await render('/');

    dispatcher.snapshot = state(16, {
      items: [{ ...merged(), step: 'handover' }],
    });
    await settle(15_000);
    element.querySelector<HTMLAnchorElement>('a[data-key="acme/shop#42"]')!.click();
    await settle(1);

    expect(TestBed.inject(Router).url).toBe('/items/acme/shop/42');
    expect(entries()).toContain('job-1');
  });

  const poimen = () => element.querySelector<HTMLAnchorElement>('app-item a[href^="poimen:"]');
  const handedOver = () => ({ ...merged(), step: 'handover' });

  it.each([
    [handedOver(), 'poimen://task?repo=acme/shop&issue=42&pr=57'],
    [{ ...handedOver(), pull: undefined }, 'poimen://task?repo=acme/shop&issue=42'],
  ])('opens a handed-over item in poimen, without writing anything', async (shown, link) => {
    dispatcher.snapshot = state(16, { items: [shown] });
    await render();

    const a = poimen()!;
    expect(a.getAttribute('href')).toBe(link);
    expect(a.getAttribute('aria-label')).toBe('Open in poimen: acme/shop #42');
    expect(a.textContent!.trim()).toBe('Open in poimen');
    expect(page()).toContain('poimen has to be installed on this computer');
    const before = dispatcher.requests.length;
    // jsdom cannot follow the link; the browser would hand it to the system.
    a.addEventListener('click', (e) => e.preventDefault());
    a.click();
    await settle();
    expect(dispatcher.requests.length).toBe(before);
  });

  it.each([
    merged(),
    { ...merged(), step: 'merged' },
    { ...handedOver(), inactive: 'withdrawn' },
  ])('has no link to poimen for any other item', async (shown) => {
    dispatcher.snapshot = state(16, { items: [shown] });
    await render();

    expect(page()).toContain('step ' + shown.step);
    expect(poimen()).toBeNull();
    expect(page()).not.toContain('poimen');
  });
});
