import { signal } from '@angular/core';
import { Renewal, Session, Start } from '../app/auth/session';
import type {
  AllowedPaths,
  ReadMe,
  ReadEvent,
  ReadEventData,
  ReadFlows,
  ReadIntake,
  ReadOpenIssue,
  ReadOpenIssues,
  ReadReachable,
  ReadReport,
  ReadReportRates,
  ReadSetting,
  ReadState,
  ReadTotals,
  ReadTrends,
  ReadReportItem,
} from '../app/data/read';
import type { ReadPrompts } from '../app/data/read-prompts';

export const origin = 'https://server.example:8444';

export class FakeSession extends Session {
  readonly name = signal('Alice Doe');
  starts: Start = 'signedIn';
  renewal: Renewal = 'renewed';
  access = 'access-1';
  renewals = 0;
  signIns = 0;
  /** Whether the sign-in can leave for the provider. */
  reachable = true;
  signOuts = 0;
  start = async () => this.starts;
  signIn = async () => {
    this.signIns++;
    return this.reachable;
  };
  signOut = () => void this.signOuts++;
  token = async () => this.access;
  renew = async () => {
    this.renewals++;
    if (this.renewal === 'renewed') {
      this.access = `access-${this.renewals + 1}`;
    }
    return this.renewal;
  };
}

export function state(position: number, more: Partial<ReadState> = {}): ReadState {
  return {
    version: 1,
    position,
    read_at: '2026-12-22T10:00:00Z',
    workers: [],
    items: [],
    waiting_jobs: [],
    leases: [],
    ...more,
  };
}

export const item = (number: number, step = 'implement') => ({
  repo: 'acme/shop',
  number,
  user: 'alice',
  step,
  sessions_used: 0,
  flow: { name: 'default', version: 1 },
});

export function event(
  position: number,
  type: string,
  data: ReadEventData = {},
  number = 42,
): ReadEvent {
  return {
    version: 1,
    position,
    time: '2026-12-22T10:00:01Z',
    type,
    item: { repo: 'acme/shop', number },
    data,
  };
}

export const totals = (more: Partial<ReadTotals> = {}): ReadTotals => ({
  version: 1,
  since: '2026-12-22T00:00:00Z',
  until: '2026-12-23T00:00:00Z',
  read_at: '2026-12-22T10:00:00Z',
  merged: 0,
  merged_by_hand: 0,
  handovers: 0,
  median_lead_seconds: null,
  median_waited_for_start_seconds: null,
  median_start_to_merged_seconds: null,
  cost: { usd: null, sessions: 0, sessions_with_cost: 0 },
  ...more,
});

export const trendFigures = (more: Partial<ReadTrends['days'][number]> = {}) => ({
  merged: 0,
  merged_by_hand: 0,
  handovers: 0,
  median_lead_seconds: null,
  median_waited_for_start_seconds: null,
  median_start_to_merged_seconds: null,
  cost: { usd: null, sessions: 0, sessions_with_cost: 0 },
  working_seconds: null,
  waiting_seconds: null,
  ...more,
});

export const trends = (more: Partial<ReadTrends> = {}): ReadTrends => ({
  version: 1,
  since: '2026-12-16T00:00:00Z',
  until: '2026-12-23T00:00:00Z',
  time_zone: 'UTC',
  read_at: '2026-12-22T10:00:00Z',
  days: [],
  repos: [],
  workers: [],
  ...more,
});

export const reportItem = (more: Partial<ReadReportItem> = {}): ReadReportItem => ({
  repo: 'acme/shop',
  number: 1,
  outcome: 'open',
  lead_seconds: null,
  sessions: {},
  cost_usd: null,
  sessions_without_cost: 0,
  review_rounds: 0,
  merged_at: null,
  handed_over_at: [],
  reverted: false,
  conflicts: 0,
  lease_losses: 0,
  ...more,
});

export const report = (
  more: Partial<Omit<ReadReport, 'rates'>> & {
    rates?: Partial<ReadReportRates>;
  } = {},
): ReadReport => ({
  version: 1,
  since: '2026-12-22T00:00:00Z',
  until: '2026-12-23T00:00:00Z',
  read_at: '2026-12-22T10:00:00Z',
  merged: 0,
  merged_by_hand: 0,
  reverted: 0,
  handovers: 0,
  conflicts: 0,
  repair_sessions: 0,
  repairs_gave_back: 0,
  stopped_sessions: 0,
  lease_losses: 0,
  faults_after_merge: 0,
  items_with_fault: 0,
  median_merge_to_report_seconds: null,
  faults: [],
  unknown_causes: [],
  without_cause: [],
  bases: [],
  flaky_checks: [],
  median_waited_for_first_session_seconds: null,
  wait_reasons: [],
  items: [],
  release_figures: {
    released: 0,
    failed: 0,
    stopped: 0,
    empty: 0,
    success_rate: null,
    median_lead_seconds: null,
  },
  releases: [],
  ...more,
  rates: {
    first_round_reviews: 0,
    first_round_approvals: 0,
    first_round_approval_share: null,
    review_rounds_per_item: null,
    new_findings_per_merged_item: null,
    handover_rate: null,
    handover_codes: [],
    faults_per_merged_item: null,
    cost_usd_per_merged_item: null,
    cost_per_merged_item_coverage: { known_sessions: 0, sessions: 0 },
    ...more.rates,
  },
});

export const reachable = (
  repos: (string | Partial<ReadReachable['repositories'][number]>)[],
  more: Partial<ReadReachable> = {},
): ReadReachable => ({
  version: 1,
  repositories: repos.map((r) => ({
    repo: '',
    default_branch: 'main',
    archived: false,
    stored: false,
    ...(typeof r === 'string' ? { repo: r } : r),
  })),
  unread: [],
  missing: {
    note: 'A repository is missing when the app is not installed for it.',
    install_url: 'https://github.example/apps/partition/installations/new',
    selected: [],
  },
  read_at: '2026-12-22T10:00:00Z',
  ...more,
});

/** A stream the test writes. */
export class Stream {
  private controller!: ReadableStreamDefaultController<Uint8Array>;
  readonly body = new ReadableStream<Uint8Array>({
    start: (c) => void (this.controller = c),
  });

  constructor(
    readonly after: number,
    readonly token: string,
  ) {}

  write(text: string): void {
    this.controller.enqueue(new TextEncoder().encode(text));
  }

  send(...events: ReadEvent[]): void {
    this.write(events.map((e) => `id: ${e.position}\ndata: ${JSON.stringify(e)}\n\n`).join(''));
  }

  end(): void {
    this.controller.close();
  }

  drop(): void {
    this.controller.error(new Error('connection reset'));
  }
}

type Answer = Response | Error | Promise<Response>;

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

/** The dispatcher as the app sees it through fetch. */
export class Dispatcher {
  /** What GET /v1/state answers now. */
  snapshot = state(10);
  /** What GET /v1/totals answers now. */
  figures = totals();
  /** What GET /v1/trends answers now. */
  trends = trends();
  /** What GET /v1/report answers now. */
  report = report();
  /** The figures of a period that ended before today, when they differ. */
  earlier?: ReadTotals;
  /** The report of a period that ended before today, when it differs. */
  earlierReport?: ReadReport;
  /** Answers of GET /v1/totals that come before the usual one, in order. */
  readonly totalsAnswers: Answer[] = [];
  /** Answers of GET /v1/report that come before the usual one, in order. */
  readonly reportAnswers: Answer[] = [];
  /** Answers of GET /v1/trends that come before the usual one, in order. */
  readonly trendAnswers: Answer[] = [];
  /** Answers that come before the usual ones, in order. */
  readonly states: Answer[] = [];
  readonly events: Answer[] = [];
  /** Answers of GET /v1/flows that come before the usual one, in order. */
  readonly flowReads: Answer[] = [];
  /** The parts of the events of an item, by the `after` they are asked with. */
  itemParts: Record<string, Answer> = {};
  findings: unknown = { version: 1, reviews: [] };
  /** What GET /v1/flows answers now; without one the dispatcher has no such path. */
  flows?: ReadFlows;
  /** What GET /v1/me answers. */
  me: ReadMe = { user: 'alice', roles: ['operator'] };
  /** What GET /v1/intake answers now. */
  intake: ReadIntake = {
    version: 1,
    read_at: '2026-12-22T10:00:00Z',
    issues: [],
    unread_repos: [],
  };
  /** Answers of GET /v1/intake that come before the usual one, in order. */
  readonly intakeReads: Answer[] = [];
  /** What GET /v1/open-issues answers now, but for the repository it is asked for. */
  openIssues: ReadOpenIssues = {
    version: 1,
    repo: 'acme/shop',
    read_at: '2026-12-22T10:00:00Z',
    refinement: false,
    issues: [],
  };
  /** Answers of GET /v1/open-issues that come before the usual one, in order. */
  readonly openIssueLists: Answer[] = [];
  /** What GET /v1/open-issue answers now, with the repository and number it is asked for. */
  openIssue: ReadOpenIssue = {
    version: 1,
    repo: 'acme/shop',
    number: 1,
    title: 'Remember the basket',
    body: 'The basket is there after a reload.',
    body_sha256: 'a'.repeat(64),
    read_at: '2026-12-22T10:00:00Z',
    refinement: false,
  };
  /** Answers of GET /v1/open-issue that come before the usual one, in order. */
  readonly openIssueReads: Answer[] = [];
  /** Answers of POST /v1/ready, in order; without one the mark is written. */
  readonly readies: Answer[] = [];
  /** Answers of POST /v1/refine, in order; without one the label is added. */
  readonly refines: Answer[] = [];
  /** What GET /v1/settings answers now. */
  settings: ReadSetting[] = [];
  /** Answers of GET /v1/settings that come before the usual one, in order. */
  readonly settingsReads: Answer[] = [];
  /** The prompts GET /v1/prompts answers now, and whether the person may change them. */
  prompts: ReadPrompts = {
    version: 1,
    may_change: false,
    required_role: 'partition-prompt-editor',
    prompts: [],
  };
  /** Answers of POST /v1/prompts, in order; without one the change is done. */
  readonly promptChanges: Answer[] = [];
  /** What GET /v1/github/repositories answers now. */
  reachable = reachable([]);
  /** Answers of GET /v1/github/repositories that come before the usual one, in order. */
  readonly lists: Answer[] = [];
  /** Answers of POST /v1/settings, in order; without one the change is done. */
  readonly changes: Answer[] = [];
  /** Answers of POST /v1/workers, in order; without one the change is done. */
  readonly workerChanges: Answer[] = [];
  /** Answers of POST /v1/slots, in order; without one the change is done. */
  readonly slots: Answer[] = [];
  /** Answers of POST /v1/priority, in order; without one the change is done. */
  readonly priorities: Answer[] = [];
  /** Answers of POST /v1/take-over, in order; without one the take-over is done. */
  readonly takeOvers: Answer[] = [];
  /** Answers of POST /v1/give-back, in order; without one the give-back is done. */
  readonly giveBacks: Answer[] = [];
  /** What GET /v1/allowed-paths answers now; without one the dispatcher has no such path. */
  allowed?: AllowedPaths;
  /** Answers of POST /v1/allowed-paths, in order; without one the change is done. */
  readonly allowances: Answer[] = [];
  /** Answers of POST /v1/dismiss-task, in order; without one the dismissal is done. */
  readonly dismissals: Answer[] = [];
  /** Answers of POST /v1/pause and /v1/unpause, in order; without one the change is done. */
  readonly pauses: Answer[] = [];
  readonly streams: Stream[] = [];
  /** Every request with its token. */
  readonly requests: { url: URL; authorization: string; init: RequestInit }[] = [];

  get stream(): Stream {
    return this.streams[this.streams.length - 1];
  }

  get stateReads(): number {
    return this.requests.filter((r) => r.url.pathname === '/v1/state').length;
  }

  readonly fetch: typeof fetch = async (input, init = {}) => {
    const url = new URL(String(input));
    const authorization = new Headers(init.headers).get('Authorization') ?? '';
    this.requests.push({ url, authorization, init });
    // As the read side does, a number that is none of an item is refused.
    const number = url.searchParams.get('number');
    if (number !== null && !/^[1-9]\d*$/.test(number)) {
      return json({ error: 'repo=<owner/repo> and number=<n> are required' }, 400);
    }
    if (url.pathname === '/v1/item-events') {
      const part = this.itemParts[url.searchParams.get('after') ?? '0'];
      if (part instanceof Error) {
        throw part;
      }
      return part ? (await part).clone() : json({ error: 'no such item' }, 404);
    }
    if (url.pathname === '/v1/findings') {
      return json(this.findings);
    }
    if (url.pathname === '/v1/flows') {
      const answer = this.flowReads.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      if (answer) {
        return answer;
      }
      return this.flows ? json(this.flows) : json({ error: 'not found' }, 404);
    }
    if (url.pathname === '/v1/intake') {
      const answer = this.intakeReads.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      return answer ?? json(this.intake);
    }
    if (url.pathname === '/v1/open-issues') {
      const answer = this.openIssueLists.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      return answer ?? json({ ...this.openIssues, repo: url.searchParams.get('repo') });
    }
    if (url.pathname === '/v1/open-issue') {
      const answer = this.openIssueReads.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      const repo = url.searchParams.get('repo');
      return answer ?? json({ ...this.openIssue, repo, number: Number(number) });
    }
    if (url.pathname === '/v1/ready' || url.pathname === '/v1/refine') {
      const ready = url.pathname === '/v1/ready';
      const answer = (ready ? this.readies : this.refines).shift();
      if (answer instanceof Error) {
        throw answer;
      }
      const { repo, number } = JSON.parse(String(init.body));
      const done = ready
        ? { mark: 'written', skip_labels: [], blockers: [], requires: [] }
        : { label: 'partition:refine', added: true };
      return answer ?? json({ version: 1, repo, number, ...done });
    }
    if (url.pathname === '/v1/me') {
      return json(this.me);
    }
    if (url.pathname === '/v1/pause' || url.pathname === '/v1/unpause') {
      const answer = this.pauses.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      if (answer) {
        // As fetch does, an answer that is still out fails when the request is aborted.
        const aborted = new Promise<never>((_, reject) =>
          init.signal?.addEventListener('abort', () => reject(init.signal?.reason)),
        );
        return Promise.race([answer, aborted]);
      }
      const { repo } = JSON.parse(String(init.body));
      return json({ version: 1, repo, changed: true, pauses: [] });
    }
    if (url.pathname === '/v1/take-over') {
      const answer = this.takeOvers.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      return answer ?? json({ version: 1, ...JSON.parse(String(init.body)), step: 'handover' });
    }
    if (url.pathname === '/v1/give-back') {
      const answer = this.giveBacks.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      if (answer) {
        // As fetch does, an answer that is still out fails when the request is aborted.
        const aborted = new Promise<never>((_, reject) =>
          init.signal?.addEventListener('abort', () => reject(init.signal?.reason)),
        );
        return Promise.race([answer, aborted]);
      }
      return json({ version: 1, ...JSON.parse(String(init.body)) });
    }
    if (url.pathname === '/v1/allowed-paths') {
      if (init.method === 'POST') {
        const answer = this.allowances.shift();
        if (answer instanceof Error) {
          throw answer;
        }
        if (answer) {
          // As fetch does, an answer that is still out fails when the request is aborted.
          const aborted = new Promise<never>((_, reject) =>
            init.signal?.addEventListener('abort', () => reject(init.signal?.reason)),
          );
          return Promise.race([answer, aborted]);
        }
        const { allow } = JSON.parse(String(init.body)) as { allow: boolean };
        this.allowed = {
          ...this.allowed!,
          allowed: allow,
          by: allow ? this.me.user : undefined,
          since: allow ? '2026-12-22T11:00:00Z' : undefined,
        };
      }
      return this.allowed ? json(this.allowed) : json({ error: 'not found' }, 404);
    }
    if (url.pathname === '/v1/dismiss-task') {
      const answer = this.dismissals.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      return answer ?? json({ version: 1, ...JSON.parse(String(init.body)), changed: true });
    }
    if (url.pathname === '/v1/slots') {
      const answer = this.slots.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      const { user, worker } = JSON.parse(String(init.body));
      return answer ?? json({ version: 1, user, worker, max: 2, used: 0, limit: null });
    }
    if (url.pathname === '/v1/workers') {
      const answer = this.workerChanges.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      const { action, user, worker } = JSON.parse(String(init.body));
      const token =
        action === 'remove'
          ? {}
          : {
              token: `ptn_token-of-${worker}`,
              command: `partition worker --token-file ${worker}.token`,
              config: `name: '${worker}'\ndispatcher_fingerprint: sha256:00ff\n`,
            };
      return answer ?? json({ version: 1, user, worker, ...token });
    }
    if (url.pathname === '/v1/priority') {
      const answer = this.priorities.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      return (
        answer ??
        json({
          version: 1,
          ...JSON.parse(String(init.body)),
          old: 'normal',
          changed: true,
          state: 'accepted',
          unreleased_blockers: [],
        })
      );
    }
    if (url.pathname === '/v1/github/repositories') {
      const answer = this.lists.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      return answer ?? json(this.reachable);
    }
    if (url.pathname === '/v1/settings') {
      if (init.method !== 'POST') {
        const answer = this.settingsReads.shift();
        if (answer instanceof Error) {
          throw answer;
        }
        return answer ?? json({ version: 1, settings: this.settings });
      }
      const answer = this.changes.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      if (answer) {
        return answer;
      }
      const change = JSON.parse(String(init.body));
      const others = (s: ReadSetting) =>
        s.name !== change.name || s.worker !== change.worker || s.repo !== change.repo;
      // As the dispatcher answers a removed repository.
      if (change.name === 'repository' && change.value === null) {
        this.settings = this.settings.filter(others);
        return json({
          version: 1,
          setting: {
            name: change.name,
            repo: change.repo,
            revision: 0,
            value: null,
          },
        });
      }
      const setting = {
        ...change,
        revision: change.revision + 1,
        by: this.me.user,
        at: '2026-12-22T10:00:00Z',
      };
      this.settings = [...this.settings.filter(others), setting];
      return json({ version: 1, setting });
    }
    if (url.pathname === '/v1/prompts') {
      if (init.method !== 'POST') {
        const role = url.searchParams.get('role');
        return json({
          ...this.prompts,
          prompts: this.prompts.prompts.filter((p) => !role || p.role === role),
        });
      }
      const answer = this.promptChanges.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      const { role } = JSON.parse(String(init.body));
      return (
        answer ??
        json({
          version: 1,
          prompt: this.prompts.prompts.find((p) => p.role === role),
        })
      );
    }
    if (url.pathname === '/v1/totals') {
      const answer = this.totalsAnswers.shift();
      if (answer !== undefined) {
        if (answer instanceof Error) {
          throw answer;
        }
        return answer;
      }
      const until = Date.parse(url.searchParams.get('until') ?? '');
      return json(this.earlier && until <= Date.now() ? this.earlier : this.figures);
    }
    if (url.pathname === '/v1/report') {
      const answer = this.reportAnswers.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      const until = Date.parse(url.searchParams.get('until') ?? '');
      // The current period ends now; only the one before ends earlier.
      return (
        answer ?? json(this.earlierReport && until < Date.now() ? this.earlierReport : this.report)
      );
    }
    if (url.pathname === '/v1/trends') {
      const answer = this.trendAnswers.shift();
      if (answer instanceof Error) {
        throw answer;
      }
      return answer ?? json(this.trends);
    }
    const stream = url.pathname === '/v1/events';
    const scripted = (stream ? this.events : this.states).shift();
    if (scripted instanceof Error) {
      throw scripted;
    }
    if (scripted) {
      // As fetch does, an answer that is still out fails when the request is aborted.
      const aborted = new Promise<never>((_, reject) =>
        init.signal?.addEventListener('abort', () => reject(init.signal?.reason)),
      );
      return Promise.race([scripted, aborted]);
    }
    if (!stream) {
      return json(this.snapshot);
    }
    const opened = new Stream(Number(url.searchParams.get('after')), authorization);
    this.streams.push(opened);
    return new Response(opened.body, { status: 200 });
  };

  static answer = json;
}
