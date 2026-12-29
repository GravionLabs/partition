import type { ReadSetting } from '../data/read';
import { defaultSkipLabels, inForce } from './labels';

/**
 * What holds by a label setting or the cost limit and its field does not show: a former name of a
 * label that counts too, the default that no skip label stands for, and that there is no limit.
 * The value itself stands in the field alone.
 */
export function notInField({ name, value }: Pick<ReadSetting, 'name' | 'value'>): string[] {
  if (name === 'daily_cost_limit') {
    return value === null ? ['No limit, the default.'] : [];
  }
  if (Array.isArray(value) && !value.length) {
    return [`Overridden, instead of ${defaultSkipLabels.join(', ')} (default).`];
  }
  const labels = value === null ? [] : [value].flat().map(String);
  return labels
    .map((label) => inForce(label))
    .filter((names, i) => names !== labels[i])
    .map((names) => `Both names count: ${names}.`);
}
