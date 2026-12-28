import { lacking, placesOf } from './prompt-names';

describe('placesOf', () => {
  it('finds a placeholder each time it stands there, also in a block of code', () => {
    const text = 'Take {item} of {repo}.\n```sh\ngh issue view {item}\n```';

    expect(placesOf(text, ['{item}', '{repo}']).map((p) => [p.from, p.to])).toEqual([
      [5, 11],
      [15, 21],
      [43, 49],
    ]);
  });

  it('does not take another name in braces for one', () => {
    expect(placesOf('{other} {item {Item} item', ['{item}'])).toEqual([]);
    expect(placesOf('{{item}}', ['{item}'])).toEqual([{ from: 1, to: 7 }]);
  });
});

describe('lacking', () => {
  it('names each placeholder that is missing', () => {
    expect(lacking('Take {item}, {item}.', ['{item}', '{repo}', '{base}'])).toEqual({
      placeholders: ['{repo}', '{base}'],
      fields: [],
    });
    expect(lacking('`{repo}`', ['{repo}'])).toEqual({ placeholders: [], fields: [] });
  });

  it('takes a field as named only in quotes or backticks', () => {
    expect(lacking('Give "met" and `evidence`, and summary.', [], ['met', 'evidence', 'summary'])).toEqual(
      { placeholders: [], fields: ['summary'] },
    );
  });
});
