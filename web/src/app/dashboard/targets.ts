/**
 * The targets of GET /v1/report as the dashboard shows them (docs/report.md). The dispatcher holds
 * each value against its target, so a value that reads like its target may still miss it.
 */

import type { ReadReport, ReadReportTarget } from '../data/read';
import type { FigureName } from '../room/figure-help';
import { decimal, number, percent } from '../room/format';

export interface TargetCard {
  /** The id of its card on the page, which the status leads to. */
  id: string;
  label: FigureName;
  value: string;
  /** "At most 20%". */
  target: string;
  result: string;
  severity: 'success' | 'danger' | 'secondary';
  icon: string;
  /** The releases behind the success rate. */
  releases?: string;
}

const hours = (seconds: number) =>
  seconds < 3600 ? `${number(Math.round(seconds / 60))} min` : `${decimal(seconds / 3600, 1)} h`;

const share = (value: number) => percent(value, 1);

const figures: Record<
  ReadReportTarget['figure'],
  { label: FigureName; text: (value: number) => string; bound: string }
> = {
  lead_p85: { label: 'Lead time, 85th percentile', text: hours, bound: 'At most' },
  handover_rate: { label: 'Handover rate', text: share, bound: 'At most' },
  conflicts_per_merged_item: {
    label: 'Conflicts per merged item',
    text: (value) => decimal(value, 2),
    bound: 'At most',
  },
  release_success_rate: { label: 'Release success rate', text: share, bound: 'At least' },
};

const results = {
  met: { result: 'Met', severity: 'success', icon: 'pi pi-check' },
  missed: { result: 'Missed', severity: 'danger', icon: 'pi pi-times-circle' },
  no_data: { result: 'No data', severity: 'secondary', icon: 'pi pi-minus-circle' },
  too_few_items: { result: 'Too few items to tell', severity: 'secondary', icon: 'pi pi-question-circle' },
} as const;

/** A card per target; none without one, also from an older dispatcher. */
export function targetCards(report: ReadReport): TargetCard[] {
  return (report.targets ?? []).map((t) => {
    const figure = figures[t.figure];
    return {
      id: `target-${t.figure.replaceAll('_', '-')}`,
      label: figure.label,
      value: t.value === null ? 'No data' : figure.text(t.value),
      target: `${figure.bound} ${figure.text(t.target)}`,
      ...results[t.result],
      ...(t.releases !== undefined && {
        releases: `${number(t.releases)} ${t.releases === 1 ? 'release' : 'releases'} behind it.`,
      }),
    };
  });
}
