import type { ReadFinding, ReadFindings } from '../data/read';
import { commitUrl, fileUrl, reviewsOf } from './review';

const of = (...rounds: ReadFinding[][]): ReadFindings => ({
  version: 1,
  repo: 'acme/shop',
  number: 42,
  reviews: rounds.map((findings, i) => ({
    job: `job-${i + 1}`,
    time: '2026-12-22T10:00:00Z',
    verdict: 'changes',
    commit: 'a'.repeat(40),
    findings,
  })),
});

const repeated = (findings: ReadFindings) =>
  [...reviewsOf(findings).values()].map((r) => r.findings.map((f) => !!f.repeated));

const finding = (path?: string, kind?: string): ReadFinding => ({ text: 't', path, kind });

describe('reviewsOf', () => {
  it('marks a finding with the path and kind of one of the review before', () => {
    const same = { ...finding('a.go', 'test-weak'), line: 3 };
    expect(
      repeated(
        of(
          [same, same],
          [
            { ...same, line: 9, text: 'other words' },
            finding('a.go', 'design'),
            finding('b.go', 'test-weak'),
          ],
        ),
      ),
    ).toEqual([
      [false, false],
      [true, false, false],
    ]);
  });

  it('looks only at the review right before', () => {
    const same = finding('a.go', 'design');
    expect(repeated(of([same], [], [same]))).toEqual([[false], [], [false]]);
  });

  it('takes a finding without a path or a known kind as new', () => {
    const open = [finding(undefined, 'design'), finding('a.go')];
    expect(repeated(of(open, open))).toEqual([
      [false, false],
      [false, false],
    ]);
  });
});

describe('the notes of a review', () => {
  it('stand apart from its findings, and are none when it gave none', () => {
    const given = of([finding('a.go', 'design')], []);
    given.reviews[0].notes = [{ text: 'A shorter name.', path: 'b.go' }];
    const [first, second] = reviewsOf(given).values();

    expect(first.notes).toEqual([{ text: 'A shorter name.', path: 'b.go' }]);
    expect(first.findings).toEqual([{ text: 't', path: 'a.go', kind: 'design' }]);
    expect(second.notes).toEqual([]);
  });
});

describe('the addresses on GitHub', () => {
  const commit = '0123456789abcdef0123456789abcdef01234567';
  const base = `https://github.com/acme/shop/blob/${commit}`;

  it('name the file, and the line when there is one', () => {
    expect(commitUrl('acme/shop', commit)).toBe(`https://github.com/acme/shop/commit/${commit}`);
    expect(fileUrl('acme/shop', commit, 'a/b c#?.go', 7)).toBe(`${base}/a/b%20c%23%3F.go#L7`);
    expect(fileUrl('acme/shop', commit, 'a.go')).toBe(`${base}/a.go`);
    expect(fileUrl('acme/shop', commit, 'docs/a.md', 2)).toBe(`${base}/docs/a.md?plain=1#L2`);
  });

  it('are none for what is no commit or no path inside the repository', () => {
    expect(commitUrl('acme/shop', '../../x')).toBeUndefined();
    expect(fileUrl('acme/shop', 'main', 'a.go')).toBeUndefined();
    for (const path of ['../../../../other/repo', '/etc/passwd', './a.go', 'a//b']) {
      expect(fileUrl('acme/shop', commit, path)).toBeUndefined();
    }
  });
});
