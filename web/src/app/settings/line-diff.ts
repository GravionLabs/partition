/** A line of a text compared with the one before it. */
export interface DiffLine {
  kind: 'same' | 'added' | 'removed';
  text: string;
}

/** The lines of `after` against those of `before`, by their longest common subsequence. */
export function lineDiff(before: string, after: string): DiffLine[] {
  const a = before.split('\n');
  const b = after.split('\n');
  // common[i][j]: the length of the common subsequence of a from i and b from j.
  const common = Array.from({ length: a.length + 1 }, () => new Uint32Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      common[i][j] =
        a[i] === b[j] ? common[i + 1][j + 1] + 1 : Math.max(common[i + 1][j], common[i][j + 1]);
    }
  }
  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      out.push({ kind: 'same', text: a[i] });
      i++;
      j++;
    } else if (i < a.length && (j === b.length || common[i + 1][j] >= common[i][j + 1])) {
      out.push({ kind: 'removed', text: a[i++] });
    } else {
      out.push({ kind: 'added', text: b[j++] });
    }
  }
  return out;
}

/** The lines that differ, each with two around it; `null` stands for those left out. */
export function changedLines(before: string, after: string): (DiffLine | null)[] {
  const lines = lineDiff(before, after);
  const near = lines.map((_, i) =>
    lines.slice(Math.max(0, i - 2), i + 3).some((l) => l.kind !== 'same'),
  );
  const out: (DiffLine | null)[] = [];
  lines.forEach((line, i) => {
    if (near[i]) {
      out.push(line);
    } else if (out.length === 0 || out[out.length - 1] !== null) {
      out.push(null);
    }
  });
  return out;
}
