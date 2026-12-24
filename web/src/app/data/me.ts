import { inject, Injectable, signal } from '@angular/core';
import { Api } from './api';
import type { ReadMe } from './read';

/** Who the person is, read once for the page that provides this. */
@Injectable()
export class Me {
  private readonly api = inject(Api);
  private readonly answered = signal<ReadMe | null>(null);
  private reading = false;

  readonly me = this.answered.asReadonly();

  /** Reads it unless it is known or on its way; a failed read is tried again with the next call. */
  async read(): Promise<void> {
    if (this.answered() || this.reading) {
      return;
    }
    this.reading = true;
    try {
      const response = await this.api.get('/v1/me', AbortSignal.timeout(10_000));
      if (response.ok) {
        this.answered.set((await response.json()) as ReadMe);
      }
    } catch {
      // Without an answer nothing is offered.
    } finally {
      this.reading = false;
    }
  }

  /** The roles may have changed. */
  forget(): void {
    this.answered.set(null);
  }
}
