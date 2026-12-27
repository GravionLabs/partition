import { inject, Injectable, signal } from '@angular/core';
import { Api, SessionEnded, TokenNotRenewed } from '../data/api';
import { Follower } from '../data/follower';
import type { ReadSetting } from '../data/read';
import { newRepository } from './repository';
import { missing } from './repository-texts';
import { refusals, saveWithin, unknownOutcome } from './setting-save';

export interface Chosen {
  repo: string;
  base: string;
}

/** What became of one of the chosen repositories. */
export interface Addition extends Chosen {
  state: 'waiting' | 'added' | 'refused';
  message: string;
}

/**
 * Adds the chosen repositories, one change after the other, and keeps what became of each. The
 * settings page provides it, so that it goes on when the dialog is closed, which says it on return.
 */
@Injectable()
export class Additions {
  private readonly api = inject(Api);
  private readonly follower = inject(Follower);
  private readonly all = signal<Addition[]>([]);
  private readonly busy = signal(false);
  readonly outcomes = this.all.asReadonly();
  readonly running = this.busy.asReadonly();
  /** Takes a setting as the dispatcher answered it. */
  answered: (setting: ReadSetting) => void = () => undefined;

  /** Forgets what was said; not while something is on its way. */
  clear(): void {
    if (!this.busy()) {
      this.all.set([]);
    }
  }

  /** Every one is sent, whatever became of those before, unless the session ended. */
  async add(chosen: Chosen[], user: string): Promise<void> {
    if (this.busy()) {
      return;
    }
    this.busy.set(true);
    this.all.set(chosen.map((c) => ({ ...c, state: 'waiting', message: 'Waiting …' })));
    try {
      for (const [at, one] of chosen.entries()) {
        const { state, message } = await this.send(one, user);
        this.all.update((all) => all.map((a, i) => (i === at ? { ...a, state, message } : a)));
        // The page reads the settings anew, also after an answer that was lost.
        void this.follower.reread();
      }
    } catch (error) {
      if (!(error instanceof SessionEnded)) {
        throw error;
      }
    } finally {
      this.busy.set(false);
    }
  }

  private async send(
    { repo, base }: Chosen,
    user: string,
  ): Promise<Pick<Addition, 'state' | 'message'>> {
    const refused = (message: string) => ({
      state: 'refused' as const,
      message,
    });
    const unknown = (why: string) => refused(`${why}, so ${unknownOutcome}`);
    const request = new AbortController();
    const unanswered = setTimeout(() => request.abort(), saveWithin);
    try {
      const response = await this.api.post(
        '/v1/settings',
        {
          name: 'repository',
          repo,
          revision: 0,
          value: newRepository(base, user),
        },
        request.signal,
      );
      const body = (await response.json().catch(() => ({}))) as {
        error?: string;
        message?: string;
        setting?: ReadSetting;
      };
      if (body.setting && (response.ok || response.status === 409)) {
        this.answered(body.setting);
        if (response.ok) {
          return {
            state: 'added',
            message: `Added. It is switched off. ${missing(repo, user)}`,
          };
        }
        return refused(
          `${body.setting.by ?? 'Someone else'} added it meanwhile. Nothing was changed.`,
        );
      }
      if (body.error === 'invalid_value' && body.message) {
        return refused(body.message);
      }
      if (body.error && Object.hasOwn(refusals, body.error)) {
        return refused(refusals[body.error]);
      }
      if (response.ok || response.status >= 500) {
        return unknown('The dispatcher failed');
      }
      return refused(`The dispatcher refused the change (status ${response.status}).`);
    } catch (error) {
      if (error instanceof SessionEnded) {
        throw error;
      }
      if (error instanceof TokenNotRenewed) {
        return refused('Your sign-in could not be renewed. Nothing was changed; try again.');
      }
      return unknown('No answer came');
    } finally {
      clearTimeout(unanswered);
    }
  }
}
