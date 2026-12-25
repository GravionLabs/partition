import { changedLines, lineDiff } from './line-diff';

describe('lineDiff', () => {
  it('marks the lines that were added and removed', () => {
    expect(lineDiff('a\nb\nc', 'a\nB\nc\nd').map((l) => `${l.kind} ${l.text}`)).toEqual([
      'same a',
      'removed b',
      'added B',
      'same c',
      'added d',
    ]);
  });

  it('leaves out what is far from a change', () => {
    const lines = changedLines('1\n2\n3\n4\n5\n6', '1\n2\n3\n4\n5\nsix');
    expect(lines.map((l) => l?.text ?? '…')).toEqual(['…', '4', '5', '6', 'six']);
  });
});
