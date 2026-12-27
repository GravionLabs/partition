/** The kinds of the review findings of a period, as the card of the findings lists them. */

import type { ReadReport } from '../data/read';
import { decimal, percent } from '../room/format';
import type { Figure } from './quality';

export const ratio = (value: number) => decimal(value, 2);

/** The new findings per merged item by kind; null without a merged item. */
export const foundKinds = (r: ReadReport) => r.rates.new_findings_per_merged_item ?? null;

/** The kinds of the findings of a period, the most frequent first and `unknown` last. */
export function kindsOf(r: ReadReport): NonNullable<Figure['kinds']> {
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
export function unkindedOf(r: ReadReport): string | undefined {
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
