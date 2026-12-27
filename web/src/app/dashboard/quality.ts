/**
 * The figures of GET /v1/report as the dashboard shows them (docs/report.md), each compared with
 * the period before. A figure without data says so and never shows 0.
 */

import type { ReadReport } from '../data/read';
import type { Outcome } from '../items/period';
import type { FigureName } from '../room/figure-help';
import { decimal, dollars, number, percent } from '../room/format';
import { handoverSentences, ruleCodes } from '../room/reason';
import { span } from '../room/time';
import { waitReason } from '../room/view';
import { type Better, judge, little, littleChange, tooFew, type Tone, type Way } from './figures';
import type { ItemsLink } from './trend-chart';

export interface Figure {
  label: FigureName;
  value: string;
  /** Better or worse than the period before, in words. */
  change: string;
  /** The direction of the change; none where there is nothing to compare or it reads the same. */
  way?: Way;
  /** The color of the change, where the figure may be judged by one. */
  tone?: Tone;
  /** What the figure counts. */
  counts: string;
  /** The most frequent reasons of the handovers that were not by rule. */
  reasons?: string[];
  /** The reasons of the handovers by rule. */
  byRule?: string[];
  /** The repositories with the most time of a red base. */
  bases?: string[];
  /** How many more repositories had a red base. */
  moreBases?: string;
  /** The new findings per merged item of each kind, the most frequent first. */
  kinds?: { kind: string; value: string }[];
  /** Which share of the findings has no kind, where one has none. */
  unkinded?: string;
  /** Whether the value is a cost that is a lower bound; said also without the details. */
  lowerBound?: boolean;
  /** The items the figure counts, when it has a set of them. */
  outcome?: Outcome;
  /** The way to these items. */
  link?: ItemsLink & { text: string };
}

export const noValue = 'No data';

/** The reasons a card names at most; a handover rate names those by rule besides. */
const topReasons = 3;

/** The repositories the card of the red bases names at most. */
const topBases = 3;

/** Whether anything is known of the period: an item in work, or a disturbance. */
function active(r: ReadReport): boolean {
  return (
    r.rates.review_rounds_per_item !== null ||
    !!(r.merged || r.merged_by_hand || r.handovers || r.reverted || r.conflicts) ||
    !!(r.lease_losses || r.stopped_sessions || r.repair_sessions) ||
    !!(r.bases.length || r.flaky_checks.length)
  );
}

/** Whether a session of the period is known. */
function ran(r: ReadReport): boolean {
  return (
    !!(r.lease_losses || r.stopped_sessions || r.repair_sessions) ||
    r.items.some((item) => Object.values(item.sessions).some((n) => n > 0))
  );
}

/** Whether a review of the period is known. */
const reviewed = (r: ReadReport) =>
  r.rates.first_round_reviews > 0 || (r.rates.review_rounds_per_item ?? 0) > 0;

const ratio = (value: number) => decimal(value, 2);

const noneSeen = 'None seen';

/** A time a base was red: in minutes below an hour, else in hours. */
const redTime = (seconds: number) => {
  if (!seconds) {
    return noneSeen;
  }
  if (seconds < 3600) {
    return span(0, seconds * 1000);
  }
  return `${decimal(seconds / 3600, 1)} h`;
};

const seen = (count: number) => (count ? number(count) : noneSeen);

/** A value within a sentence. */
const within = (text: string) => (text === noneSeen ? noneSeen.toLowerCase() : text);

interface Spec {
  label: FigureName;
  /** Null without data. */
  pick: (r: ReadReport) => number | null;
  text: (value: number) => string;
  /** Which way is better. */
  better: Better;
  counts: (r: ReadReport) => string;
  outcome?: Outcome;
}

const reason = (code: string) => {
  if (code === 'unknown') {
    return 'No reason code was recorded.';
  }
  return Object.hasOwn(handoverSentences, code) ? handoverSentences[code] : code;
};

function figure(spec: Spec, now: ReadReport, before: ReadReport, days: number): Figure {
  const past = `the ${number(days)} days before`;
  const value = spec.pick(now);
  const then = spec.pick(before);
  let change: string;
  let way: Way | undefined;
  let tone: Tone | undefined;
  if (value === null) {
    change = 'No comparison: no data for this period.';
  } else if (then === null) {
    change = `No comparison: no data for ${past}.`;
  } else if (spec.text(value) === spec.text(then)) {
    // What reads the same is not called better or worse.
    change = `Neither better nor worse: the same as in ${past}.`;
  } else if (little(value, then)) {
    change = littleChange(spec.text(value), spec.text(then), past);
  } else {
    const from = spec.text(then);
    const few = tooFew(now, before, within(spec.text(value)), within(from), past);
    if (few) {
      change = few;
    } else {
      const judged = judge(value, then, spec.better, true);
      const { word } = judged;
      way = judged.way;
      tone = judged.tone;
      change =
        from === noneSeen
          ? `${word}: none was seen in ${past}.`
          : `${word}: ${way} from ${from} in ${past}.`;
    }
  }
  return {
    label: spec.label,
    value: value === null ? noValue : spec.text(value),
    change,
    way,
    tone,
    counts: spec.counts(now),
    ...(spec.outcome && { outcome: spec.outcome }),
  };
}

/** A count that is data once `known` says the period has any. */
const count = (
  label: FigureName,
  pick: (r: ReadReport) => number,
  known: (r: ReadReport) => boolean,
  counts: string,
  text: (value: number) => string = number,
): Spec => ({
  label,
  pick: (r) => (known(r) ? pick(r) : null),
  text,
  better: 'lower',
  counts: () => counts,
});

/** The new findings per merged item by kind; null without a merged item. */
const foundKinds = (r: ReadReport) => r.rates.new_findings_per_merged_item ?? null;

/** The new findings per merged item of all kinds. */
const findings: Spec = {
  label: 'Findings per item',
  pick: (r) => foundKinds(r)?.reduce((sum, k) => sum + k.findings_per_merged_item, 0) ?? null,
  text: ratio,
  better: 'lower',
  counts: () =>
    'New review findings of all kinds of the items merged in the period, divided by the ' +
    'number of these items.',
};

/** The kinds of the findings of a period, the most frequent first and `unknown` last. */
function kindsOf(r: ReadReport): NonNullable<Figure['kinds']> {
  return [...(foundKinds(r) ?? [])]
    .sort(
      (a, b) =>
        Number(a.kind === 'unknown') - Number(b.kind === 'unknown') ||
        b.findings_per_merged_item - a.findings_per_merged_item ||
        a.kind.localeCompare(b.kind),
    )
    .map((k) => ({ kind: k.kind, value: ratio(k.findings_per_merged_item) }));
}

/** Which share of the findings of a period has no kind; none where every finding has one. */
function unkindedOf(r: ReadReport): string | undefined {
  const kinds = foundKinds(r) ?? [];
  const sum = kinds.reduce((all, k) => all + k.findings_per_merged_item, 0);
  const without = kinds.find((k) => k.kind === 'unknown')?.findings_per_merged_item ?? 0;
  if (!without) {
    return undefined;
  }
  const share = without / sum;
  // A share that is not 0 never reads as 0.
  const text = share < 0.01 ? `Less than ${percent(0.01)}` : percent(share);
  return `${text} of the findings have no kind.`;
}

export function quality(now: ReadReport, before: ReadReport, days: number): Figure[] {
  const specs: Spec[] = [
    {
      label: 'First-pass rate',
      pick: (r) => r.rates.first_round_approval_share,
      text: percent,
      better: 'higher',
      counts: (r) => {
        const { first_round_approvals: approved, first_round_reviews: all } = r.rates;
        const what = 'The share of the first reviews of an item that approved';
        return all ? `${what}: ${number(approved)} of ${number(all)}.` : `${what}.`;
      },
    },
    {
      label: 'Review rounds',
      pick: (r) => (reviewed(r) ? r.rates.review_rounds_per_item : null),
      text: ratio,
      better: 'lower',
      counts: () =>
        'Reviews that ended with a verdict, divided by the items in work in the period.',
    },
    findings,
    {
      label: 'Escaped faults',
      pick: (r) => r.rates.faults_per_merged_item,
      text: ratio,
      better: 'lower',
      counts: (r) => {
        const what =
          'Bug issues that name an item merged in the period as their cause, divided by the ' +
          'number of these items';
        const faults = r.faults_after_merge;
        const found =
          r.rates.faults_per_merged_item === null
            ? ''
            : `: ${number(faults)} ${faults === 1 ? 'fault' : 'faults'}`;
        return `${what}${found}. Later faults still count, so a young period looks better than it is.`;
      },
    },
    {
      ...count(
        'Reverted merges',
        (r) => r.reverted,
        active,
        'Items whose merge a person took back in the period.',
      ),
      outcome: 'reverted',
    },
    {
      label: 'Cost per item',
      pick: (r) => r.rates.cost_usd_per_merged_item,
      text: dollars,
      better: 'lower',
      counts: (r) => {
        const { known_sessions: known, sessions } = r.rates.cost_per_merged_item_coverage;
        const what = 'The known cost of the sessions of the merged items, divided by their number';
        if (!sessions) {
          return `${what}.`;
        }
        const bound = known < sessions ? ', so it is a lower bound' : '';
        return `${what}; known for ${number(known)} of ${number(sessions)} sessions${bound}.`;
      },
    },
  ];
  return specs.map((spec) => {
    const out = {
      ...figure(spec, now, before, days),
      ...(spec === findings && { kinds: kindsOf(now), unkinded: unkindedOf(now) }),
    };
    const { known_sessions: known, sessions } = before.rates.cost_per_merged_item_coverage;
    const cost = now.rates.cost_per_merged_item_coverage;
    if (spec.text === dollars && out.value !== noValue && cost.known_sessions < cost.sessions) {
      out.lowerBound = true;
    }
    // A cost compared with a lower bound says so.
    if (spec.text === dollars && out.value !== noValue && known < sessions) {
      out.change += ` Then it was known for ${number(known)} of ${number(sessions)} sessions.`;
    }
    return out;
  });
}

/** What took the most of the wait for the first session of the merged items, each with its share. */
export function waitReasons(report: ReadReport): string[] {
  return (report.wait_reasons ?? [])
    .filter((w) => w.part === 'waited_for_first_session')
    .slice(0, topReasons)
    .map((w) => {
      const sentence =
        w.reason === 'unknown' ? 'No reason was recorded.' : waitReason({ reason: w.reason });
      return `${sentence} (${percent(w.share)})`;
    });
}

/** How many releases ended well and how long one took; only of a report that has them. */
export function releaseCards(now: ReadReport, before: ReadReport, days: number): Figure[] {
  const figures = now.release_figures;
  if (!figures) {
    return [];
  }
  const past = `the ${number(days)} days before`;
  const counted = (r: ReadReport) => {
    const f = r.release_figures;
    return f ? f.released + f.failed + f.stopped : 0;
  };
  // A period in which nothing happened at all is not one with 0 releases.
  const then =
    before.release_figures && (active(before) || (before.releases?.length ?? 0) > 0)
      ? before.release_figures.released
      : null;
  let change: string;
  let way: Way | undefined;
  if (then === null) {
    change = `No comparison: no data for ${past}.`;
  } else if (figures.released === then) {
    change = `No change: the same as in ${past}.`;
  } else if (little(figures.released, then)) {
    change = littleChange(number(figures.released), number(then), past);
  } else {
    const few = tooFew(now, before, number(figures.released), number(then), past);
    if (few) {
      change = few;
    } else {
      // More releases are not better, so the number says only that it changed.
      way = figures.released > then ? 'up' : 'down';
      change = `Changed: ${way} from ${number(then)} in ${past}.`;
    }
  }
  const released: Figure = {
    label: 'Releases released',
    value: number(figures.released),
    change,
    way,
    counts: 'Releases that ended in the period as released.',
  };
  const rate: Spec = {
    label: 'Release success rate',
    pick: (r) => r.release_figures?.success_rate ?? null,
    text: percent,
    better: 'higher',
    counts: (r) => {
      const what = 'Released, divided by released, failed and stopped';
      const f = r.release_figures!;
      const all = counted(r);
      return all
        ? `${what}: ${number(f.released)} of ${number(all)} (${number(f.failed)} failed, ` +
            `${number(f.stopped)} stopped). Releases with nothing new are not counted: ` +
            `${number(f.empty)}.`
        : `${what}.`;
    },
  };
  const lead: Spec = {
    label: 'Median time to release',
    pick: (r) => r.release_figures?.median_lead_seconds ?? null,
    text: (seconds) => span(0, seconds * 1000),
    better: 'lower',
    counts: () => 'From the request to the release, of the released ones.',
  };
  return [released, ...[rate, lead].map((spec) => figure(spec, now, before, days))];
}

/** How many of the handovers were by rule and how many were not; empty without one. */
function byRuleText(r: ReadReport): string {
  let ruled = 0;
  let other = 0;
  for (const c of r.rates.handover_codes) {
    if (ruleCodes.has(c.code)) {
      ruled += c.count;
    } else {
      other += c.count;
    }
  }
  return ruled || other ? ` ${number(ruled)} by rule, ${number(other)} for another reason.` : '';
}

function handoverRate(now: ReadReport, before: ReadReport, days: number): Figure {
  const handovers: Spec = {
    label: 'Handover rate',
    outcome: 'handed_over',
    pick: (r) => r.rates.handover_rate,
    text: percent,
    better: 'lower',
    counts: (r) =>
      r.rates.handover_rate === null
        ? 'The share of the items in work that were handed over to a person.'
        : 'The share of the items in work that were handed over to a person. ' +
          `Handovers in the period: ${number(r.handovers)}.` +
          byRuleText(r),
  };
  const rate = figure(handovers, now, before, days);
  const named = (byRule: boolean) =>
    now.rates.handover_codes
      .filter((c) => ruleCodes.has(c.code) === byRule)
      .map((c) => `${reason(c.code)} (${number(c.count)})`);
  const others = named(false).slice(0, topReasons);
  const ruled = named(true);
  return {
    ...rate,
    ...(others.length && { reasons: others }),
    ...(ruled.length && { byRule: ruled }),
  };
}

/**
 * The conflicts per merged item, with the number of all conflicts below; the number alone with a
 * dispatcher that does not send the figure.
 */
function conflicts(now: ReadReport, before: ReadReport, days: number): Figure {
  if (now.rates.conflicts_per_merged_item === undefined) {
    const spec = count(
      'Conflicts',
      (r) => r.conflicts,
      active,
      'Conflicts with the base, found before a review or at a merge.',
    );
    return figure({ ...spec, outcome: 'conflicts' }, now, before, days);
  }
  const spec: Spec = {
    label: 'Conflicts per merged item',
    outcome: 'conflicts',
    pick: (r) => r.rates.conflicts_per_merged_item ?? null,
    text: ratio,
    better: 'lower',
    counts: (r) => {
      const what =
        'Conflicts with the base of the items merged in the period, divided by their number.';
      return active(r)
        ? `${what} All conflicts in the period, found before a review or at a merge: ` +
            `${number(r.conflicts)}.`
        : what;
    },
  };
  return figure(spec, now, before, days);
}

/** The longest time the base of one repository was red, with the repositories that had most. */
function redBases(now: ReadReport, before: ReadReport, days: number): Figure {
  const spec = count(
    'Time a base was red',
    // A base seen red for less than a second was seen all the same.
    (r) => r.bases.reduce((most, base) => Math.max(most, base.red_seconds, 1), 0),
    active,
    'The longest time the base branch of one repository was seen red.',
    redTime,
  );
  const out = figure(spec, now, before, days);
  if (!now.bases.length) {
    return out;
  }
  const bases = [...now.bases]
    .sort((a, b) => b.red_seconds - a.red_seconds || a.repo.localeCompare(b.repo))
    .slice(0, topBases)
    .map((b) => `${b.repo}: ${redTime(b.red_seconds || 1)}${b.red_at_end ? ', still red' : ''}`);
  const more = now.bases.length - bases.length;
  return {
    ...out,
    bases,
    ...(more > 0 && {
      moreBases: `${number(more)} more ${more === 1 ? 'repository' : 'repositories'}.`,
    }),
  };
}

export function disturbances(now: ReadReport, before: ReadReport, days: number): Figure[] {
  return [
    handoverRate(now, before, days),
    conflicts(now, before, days),
    ...[
      count('Repair sessions', (r) => r.repair_sessions, ran, 'Sessions that repair a disturbance.'),
      count(
        'Stopped sessions',
        (r) => r.stopped_sessions,
        ran,
        'Sessions that were cancelled before their result.',
      ),
    ].map((spec) => figure(spec, now, before, days)),
    figure(
      {
        ...count(
          'Lease losses',
          (r) => r.lease_losses,
          ran,
          'Sessions whose worker was not heard from until the lease expired.',
        ),
        outcome: 'lease_losses',
      },
      now,
      before,
      days,
    ),
    redBases(now, before, days),
    figure(
      count(
        'Flaky checks',
        (r) => r.flaky_checks.length,
        active,
        'Checks that failed and later passed on the same commit. Only a check that was run ' +
          'again shows it.',
        seen,
      ),
      now,
      before,
      days,
    ),
  ];
}
