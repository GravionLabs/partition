// Writes issues for the errors of a report: node signals.mjs <report.json>.
// It reads GITHUB_REPOSITORY, GITHUB_TOKEN, GITHUB_API_URL and, for links to the
// error tracker, SIGNALS_TRACKER_URL. The rules are in rules.mjs.
//
// Its output goes into the log of a workflow, which is public in a public
// repository: nothing of the report is printed.
import { readFileSync } from 'node:fs';
import { allowed, choose, issueText, readMark } from './rules.mjs';

// The author of the issues a workflow writes with its own token. Only their
// issues count: anybody can write the mark into an issue of their own.
const author = 'github-actions[bot]';

async function github(path, body) {
  const response = await fetch(`${process.env.GITHUB_API_URL || 'https://api.github.com'}/repos/${process.env.GITHUB_REPOSITORY}${path}`, {
    method: body ? 'POST' : 'GET',
    headers: {
      accept: 'application/vnd.github+json',
      authorization: `Bearer ${process.env.GITHUB_TOKEN}`,
      'user-agent': 'signals',
    },
    body: body && JSON.stringify(body),
  });
  if (!response.ok) throw new Error(`GitHub answered ${response.status} to ${body ? 'a write' : 'a read'}`);
  return response.json();
}

// The signal issues there are, open and closed.
async function signalIssues() {
  const issues = [];
  for (let page = 1; ; page++) {
    const found = await github(`/issues?state=all&creator=${encodeURIComponent(author)}&per_page=100&page=${page}`);
    for (const issue of found) {
      const mark = readMark(issue.body);
      if (mark && !issue.pull_request && issue.user?.login === author) issues.push({ ...issue, ...mark });
    }
    if (found.length < 100) return issues;
  }
}

function read(file) {
  let report;
  try {
    report = JSON.parse(readFileSync(file, 'utf8'));
  } catch {
    // The message of the parser quotes the text it read.
    throw new Error('the report cannot be read as JSON');
  }
  if (!Array.isArray(report?.errors)) throw new Error('the report has no list "errors"');
  return report.errors;
}

async function main(file) {
  const errors = read(file);
  const signals = errors.map((e) => allowed(e, process.env.SIGNALS_TRACKER_URL)).filter(Boolean);
  const { private: isPrivate } = await github('');
  const { chosen, withheld } = choose(signals, await signalIssues(), isPrivate === true, new Date());
  for (const signal of chosen) {
    const { number } = await github('/issues', issueText(signal));
    console.log(`wrote issue #${number}`);
  }
  console.log(`${errors.length} errors in the report, ${chosen.length} issues written`);
  if (errors.length > signals.length) console.log(`${errors.length - signals.length} errors have no usable type or place`);
  if (withheld > 0) console.log(`not written, as they may be security flaws: ${withheld}; look in the error tracker`);
}

try {
  await main(process.argv[2]);
} catch (error) {
  console.error(error.message);
  process.exitCode = 1;
}
