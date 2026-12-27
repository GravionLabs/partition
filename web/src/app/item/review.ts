import type { ReadEvidence, ReadFinding, ReadFindings, ReadNote } from '../data/read';

export interface ReviewFinding extends ReadFinding {
  /** The review before had a finding with the same path and kind. */
  repeated?: boolean;
}

/** One review of an item as its entry shows it. */
export interface Review {
  /** The reviewed commit; the lines of the findings are those of it. */
  commit: string;
  findings: ReviewFinding[];
  /** Empty when the review gave none that can be read. */
  evidence: ReadEvidence[];
  /** What it saw that does not block; no finding, and never counted as one. */
  notes: ReadNote[];
}

/**
 * The reviews by the id of their session. A finding is repeated by the rule of
 * the report (internal/report/findings.go): the review before had one with the
 * same path and kind, and one without a path or of no known kind is always new.
 */
export function reviewsOf(findings?: ReadFindings): Map<string, Review> {
  const reviews = new Map<string, Review>();
  let before = new Set<string>();
  // They come the oldest first.
  for (const review of findings?.reviews ?? []) {
    const places = new Set<string>();
    const marked = review.findings.map((finding) => {
      if (!finding.path || !finding.kind) {
        return finding;
      }
      const place = JSON.stringify([finding.path, finding.kind]);
      places.add(place);
      return before.has(place) ? { ...finding, repeated: true } : finding;
    });
    before = places;
    reviews.set(review.job, {
      commit: review.commit,
      findings: marked,
      evidence: review.evidence ?? [],
      notes: review.notes ?? [],
    });
  }
  return reviews;
}

const hash = /^[0-9a-f]{7,64}$/i;

/** The address of a commit on GitHub; undefined for what is no commit. */
export function commitUrl(repo: string, commit: string): string | undefined {
  return hash.test(commit) ? `https://github.com/${repo}/commit/${commit}` : undefined;
}

/**
 * The address of a file, or of a line of it, at a commit on GitHub. The path is
 * text of a session: one that is no path inside the repository has no address.
 */
export function fileUrl(
  repo: string,
  commit: string,
  path: string,
  line?: number,
): string | undefined {
  const parts = path.split('/');
  if (!hash.test(commit) || parts.some((p) => p === '' || p === '.' || p === '..')) {
    return undefined;
  }
  const file = `https://github.com/${repo}/blob/${commit}/${parts.map(encodeURIComponent).join('/')}`;
  if (!line) {
    return file;
  }
  // GitHub renders Markdown, where a line has no anchor but in the source.
  const source = /\.(md|markdown)$/i.test(path) ? '?plain=1' : '';
  return `${file}${source}#L${line}`;
}
