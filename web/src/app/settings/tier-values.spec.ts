import { builtInTier, chosenTiers, tierLines, tierRows } from './tier-values';
import { describeWorkerValues, workerNotes } from './worker-values';

const claude = { harness: 'claude', tiers: ['deep'], efforts: ['high'] };

describe('tierRows', () => {
  it('has the tiers of the flows, of the worker and those set, with what is offered', () => {
    const rows = tierRows([claude], { claude: { review: { model: 'old' } } });

    expect(rows.map((r) => r.tier)).toEqual(['deep', 'fast', 'review', 'standard', 'strong']);
    expect(rows[0]).toEqual({
      harness: 'claude',
      tier: 'deep',
      efforts: ['high'],
    });
  });

  it('offers the efforts of every worker once', () => {
    const rows = tierRows([claude, { harness: 'claude', efforts: ['low', 'high'] }]);

    expect(rows[0].efforts).toEqual(['high', 'low']);
  });

  it('has no row without a worker that offers one, and only the set ones of such a harness', () => {
    expect(tierRows([])).toEqual([]);
    expect(tierRows([], { claude: { standard: { effort: 'low' } } })).toEqual([
      { harness: 'claude', tier: 'standard', efforts: [] },
    ]);
  });
});

describe('builtInTier', () => {
  it('has the effort only with its own model', () => {
    expect(builtInTier('claude', 'fast', 'model', false)).toBe('haiku');
    expect(builtInTier('claude', 'fast', 'effort', false)).toBe('low');
    expect(builtInTier('claude', 'fast', 'effort', true)).toContain('the harness');
    expect(builtInTier('claude', 'deep', 'model', false)).toContain('the harness');
  });
});

describe('chosenTiers', () => {
  const current = { claude: { standard: { model: 'opus', effort: 'high' } } };

  it('sets and takes away one value and leaves the rest', () => {
    expect(
      chosenTiers(current, [
        { harness: 'claude', tier: 'strong', field: 'effort', value: 'max' },
        { harness: 'claude', tier: 'standard', field: 'model', value: '' },
      ]),
    ).toEqual({ claude: { standard: { effort: 'high' }, strong: { effort: 'max' } } });
    expect(current.claude.standard.model).toBe('opus');
  });

  it('is nothing when the last value goes', () => {
    expect(
      chosenTiers(current, [
        { harness: 'claude', tier: 'standard', field: 'model', value: '' },
        { harness: 'claude', tier: 'standard', field: 'effort', value: '' },
      ]),
    ).toBeUndefined();
  });
});

describe('the tiers as text', () => {
  const tiers = { claude: { standard: { model: 'opus', effort: 'high' } } };

  it('is a line per tier, also in the settings of a worker', () => {
    expect(tierLines(tiers)).toEqual(['claude, tier standard: model opus, effort high']);
    expect(describeWorkerValues({ tiers })).toEqual(tierLines(tiers));
  });

  it('says for whom a changed default holds', () => {
    expect(workerNotes(null, { tiers }, []).join(' ')).toContain('Models: the change holds');
    expect(workerNotes({ tiers }, { tiers }, [])).toEqual([]);
  });
});
