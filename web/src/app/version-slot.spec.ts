import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Api } from './data/api';
import { Follower } from './data/follower';
import { Me } from './data/me';
import type { ReadVersions } from './data/read-instance';
import { StateStore } from './data/state.store';
import { VersionSlot } from './version-slot';

@Component({
  imports: [VersionSlot],
  template: `<ng-container [appVersionSlot]="state()" />`,
})
class Bar {
  readonly state = signal<ReadVersions | null>(null);
}

const newest = (version: string, newer: boolean): ReadVersions => ({
  newest_release: { version, newer, read_at: '2026-12-22T09:00:00Z', unread: false },
});

describe('The place of the newer release', () => {
  it('has nothing without one, and then shows it and what the state says later', async () => {
    TestBed.configureTestingModule({
      providers: [
        { provide: Api, useValue: {} },
        { provide: Follower, useValue: {} },
        { provide: Me, useValue: { me: signal(null), read: async () => undefined } },
        { provide: StateStore, useValue: { connection: signal('live'), skew: signal(0) } },
      ],
    });
    const fixture = TestBed.createComponent(Bar);
    const element = fixture.nativeElement as HTMLElement;
    const shown = () => element.querySelector('button')?.getAttribute('aria-label');

    fixture.componentInstance.state.set(newest('1.0.0', false));
    await fixture.whenStable();
    expect(element.querySelector('app-version-status')).toBeNull();

    fixture.componentInstance.state.set(newest('1.1.0', true));
    await vi.waitFor(async () => {
      await fixture.whenStable();
      expect(shown()).toBe('1.1.0 available');
    });

    fixture.componentInstance.state.set(newest('1.2.0', true));
    await fixture.whenStable();
    expect(shown()).toBe('1.2.0 available');
    expect(element.querySelectorAll('app-version-status').length).toBe(1);
  });

  it('shows an admin the check for updates without a newer release', async () => {
    const me = signal<{ roles: string[] } | null>(null);
    const read = vi.fn(async () => me.set({ roles: ['admin'] }));
    TestBed.configureTestingModule({
      providers: [
        { provide: Api, useValue: {} },
        { provide: Follower, useValue: {} },
        { provide: Me, useValue: { me, read } },
        { provide: StateStore, useValue: { connection: signal('live'), skew: signal(0) } },
      ],
    });
    const fixture = TestBed.createComponent(Bar);
    fixture.componentInstance.state.set(newest('1.0.0', false));
    await vi.waitFor(async () => {
      await fixture.whenStable();
      const button = (fixture.nativeElement as HTMLElement).querySelector('button');
      expect(button?.getAttribute('aria-label')).toBe('Check for updates');
    });
    expect(read).toHaveBeenCalledTimes(1);
  });
});
