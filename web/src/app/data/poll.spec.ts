import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { injectPolled, type Polled } from './poll';

describe('injectPolled', () => {
  const what = signal('a');
  let polled: Polled<string>;
  let visibility: DocumentVisibilityState;
  let asked: AbortSignal[];
  let fail: boolean;

  const settle = (ms = 0) => vi.advanceTimersByTimeAsync(ms);

  beforeEach(async () => {
    vi.useFakeTimers();
    visibility = 'visible';
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
    what.set('a');
    asked = [];
    fail = false;
    polled = TestBed.runInInjectionContext(() =>
      injectPolled(1_000, () => {
        const key = what();
        return {
          key,
          read: async (request) => {
            asked.push(request);
            if (fail) {
              throw new Error('no');
            }
            return `${key}${asked.length}`;
          },
        };
      }),
    );
    TestBed.tick();
    await settle();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('reads at once, then while the page is visible and when it becomes so', async () => {
    expect(polled.value()).toBe('a1');

    await settle(1_000);
    expect(polled.value()).toBe('a2');

    visibility = 'hidden';
    await settle(5_000);
    document.dispatchEvent(new Event('visibilitychange'));
    expect(asked.length).toBe(2);

    visibility = 'visible';
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(polled.value()).toBe('a3');
  });

  it('keeps the value when a read fails, but not for another key', async () => {
    fail = true;
    await settle(1_000);
    expect([polled.value(), polled.failed()]).toEqual(['a1', true]);

    fail = false;
    await settle(1_000);
    expect([polled.value(), polled.failed()]).toEqual(['a3', false]);

    fail = true;
    what.set('b');
    TestBed.tick();
    await settle();
    expect([polled.value(), polled.failed()]).toEqual([null, true]);
  });

  it('ends the request that is out for a newer one, and on destroy', async () => {
    await settle(1_000);
    expect(asked[0].aborted).toBe(true);
    expect(asked[1].aborted).toBe(false);

    TestBed.resetTestingModule();
    expect(asked[1].aborted).toBe(true);
    await settle(5_000);
    expect(asked.length).toBe(2);
  });

  it.each(['room/today.ts', 'dashboard/dashboard-page.ts'])('is how %s polls', (file) => {
    // `ng test` runs in web/.
    const source = readFileSync(resolve(process.cwd(), 'src/app', file), 'utf8');
    expect(source).toContain('injectPolled<');
    expect(source).not.toMatch(/setInterval|visibilitychange/);
  });
});
