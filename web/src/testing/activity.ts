import type { ReadActivity } from '../app/data/read-activity';

/** GET /v1/activity as the app sees it. */
export class FakeActivity {
  /** What it answers now, but for the period it is asked for. */
  now: Pick<ReadActivity, 'merges' | 'spans'> = { merges: [], spans: [] };
  /** Answers that come before the usual one, in order. */
  readonly first: (Response | Error)[] = [];

  answer(url: URL): Response {
    const answer = this.first.shift();
    if (answer instanceof Error) {
      throw answer;
    }
    return (
      answer ??
      new Response(
        JSON.stringify({
          version: 1,
          since: url.searchParams.get('since'),
          until: url.searchParams.get('until'),
          read_at: '2026-12-22T10:00:00Z',
          ...this.now,
        }),
      )
    );
  }
}
