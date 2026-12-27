/**
 * The model and effort of a tier in the settings of workers (docs/worker.md, "Model and effort"):
 * what can be chosen, what was chosen, and both as text.
 */
export interface TierValue {
  model?: string;
  effort?: string;
}

/** By harness and tier. */
export type Tiers = Record<string, Record<string, TierValue>>;

export type TierField = keyof TierValue;

/** A harness of a worker with what the store may set for it. */
export interface Offered {
  harness: string;
  models: string[];
  tiers?: string[];
  efforts?: string[];
}

/** The tiers of the flows, offered also when a worker's file does not name them. */
const flowTiers = ['standard', 'strong'];

export interface TierRow {
  harness: string;
  tier: string;
  models: string[];
  efforts: string[];
}

const union = (all: (string[] | undefined)[]) => [...new Set(all.flatMap((a) => a ?? []))];

/** A row per harness and tier, of what the workers offer and what `values` set. */
export function tierRows(offered: Offered[], ...values: (Tiers | undefined)[]): TierRow[] {
  const harnesses = union([
    offered.map((o) => o.harness),
    ...values.map((v) => Object.keys(v ?? {})),
  ]).sort();
  return harnesses.flatMap((harness) => {
    const of = offered.filter((o) => o.harness === harness);
    const tiers = union([
      of.length ? flowTiers : [],
      ...of.map((o) => o.tiers),
      ...values.map((v) => Object.keys(v?.[harness] ?? {})),
    ]).sort();
    const models = union(of.map((o) => o.models));
    const efforts = union(of.map((o) => o.efforts));
    return tiers.map((tier) => ({ harness, tier, models, efforts }));
  });
}

/** One choice of a person; `''` takes the value away. */
export interface Choice {
  harness: string;
  tier: string;
  field: TierField;
  value: string;
}

/** `current` with the choices; `undefined` when nothing is left. */
export function chosenTiers(current: Tiers | undefined, choices: Choice[]): Tiers | undefined {
  const next: Tiers = structuredClone(current ?? {});
  for (const { harness, tier, field, value } of choices) {
    const tiers = (next[harness] ??= {});
    const held = (tiers[tier] ??= {});
    if (value) {
      held[field] = value;
    } else {
      delete held[field];
    }
    if (!Object.keys(held).length) {
      delete tiers[tier];
    }
    if (!Object.keys(tiers).length) {
      delete next[harness];
    }
  }
  return Object.keys(next).length ? next : undefined;
}

export const tierText = ({ model, effort }: TierValue) =>
  [model && `model ${model}`, effort && `effort ${effort}`].filter(Boolean).join(', ');

/** A line per tier that has a value. */
export const tierLines = (tiers: Tiers | undefined): string[] =>
  Object.entries(tiers ?? {}).flatMap(([harness, of]) =>
    Object.entries(of).map(([tier, value]) => `${harness}, tier ${tier}: ${tierText(value)}`),
  );
