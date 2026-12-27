// The rules of the signal issues: which values of a report an issue may hold,
// which errors are written and what the issue says. No request is made here.
// The page docs/signals.md describes them.
import { createHash } from 'node:crypto';

export const limits = { perDay: 3, open: 10, frames: 20 };

// What looks like a secret or an address is left out, also where the shape of a
// field would allow it.
const forbidden = [
  /gh[opusr]_|github_pat_|glpat-|xox[abprs]-|AKIA[0-9A-Z]{8}|sk[-_](live|test|ant|proj)|eyJ[\w-]{8,}/,
  // A long run with digits, a long hex number and a UUID: a key or the
  // identifier of a user or session. A long name of a class has no digit.
  /(?=[A-Za-z0-9+_=-]*\d)[A-Za-z0-9+_=-]{40,}/,
  /[0-9a-f]{32,}|[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}/i,
  /(\d{1,3}\.){3}\d{1,3}/,
  /[^/@\s]@[\w-]+\.\w/,
];

const clean = (value, shape, max) =>
  typeof value === 'string' && value.length <= max && shape.test(value) && !forbidden.some((f) => f.test(value))
    ? value
    : undefined;

const typeShape = /^\*?[A-Za-z_][\w$]*((\.|::|\\|\/)\*?[A-Za-z_][\w$]*)*$/;
const functionShape = /^[\w$.:<>()*[\]~-]+$/;
// A part of a relative path. "@" starts the name of a scoped package only.
const segment = /^@?[\w.+\-()[\]$]+$/;
const versionShape = /^v?\d{1,6}(\.\d{1,6}){0,2}(-[0-9A-Za-z]{1,20}(\.[0-9A-Za-z]{1,20}){0,3})?$/;
const timeShape = /^\d{4}-\d\d-\d\dT\d\d:\d\d(:\d\d(\.\d+)?)?(Z|[+-]\d\d:\d\d)$/;

// A file is written only as a path below the repository: an absolute path and a
// home folder name the user of a machine, and a URL can hold parameters.
function cleanFile(value) {
  const path = clean(value, /^[^\\:?#~]+$/, 200);
  if (path === undefined) return undefined;
  const parts = path.replace(/^\.\//, '').split('/');
  if (parts.some((p) => !segment.test(p) || p === '..' || p === '.')) return undefined;
  if (parts.some((p, i) => i < parts.length - 1 && /^(users|home)$/i.test(p))) return undefined;
  return parts.join('/');
}

function cleanTime(value) {
  if (clean(value, timeShape, 40) === undefined) return undefined;
  const time = new Date(value);
  return Number.isNaN(time.getTime()) ? undefined : time.toISOString();
}

// A link is written only when it leads below the address of the error tracker.
function cleanLink(value, tracker) {
  if (!tracker || typeof value !== 'string' || value.length > 300 || !URL.canParse(value)) return undefined;
  const url = new URL(value);
  const base = new URL(tracker.endsWith('/') ? tracker : `${tracker}/`);
  const plain = url.protocol === 'https:' && !url.username && !url.password && !url.search && !url.hash;
  if (!plain || url.origin !== base.origin || !url.pathname.startsWith(base.pathname)) return undefined;
  return /^[\w\-./]*$/.test(url.pathname) && !forbidden[0].test(url.pathname) && !/[^/]@|(\d{1,3}\.){3}\d/.test(url.pathname) ? url.href : undefined;
}

const count = (value) => (Number.isSafeInteger(value) && value >= 0 ? value : undefined);

function cleanFrame(frame) {
  const file = cleanFile(frame?.file);
  if (file === undefined) return undefined;
  return { file, function: clean(frame.function, functionShape, 120), line: count(frame.line) };
}

// Errors of these kinds, in these places or with these words may be a security
// flaw. Too many is the safe side: the error stays in the error tracker.
// Signing in: "login", "log-in", "signIn", "sign-on", in any case. The words
// that only start so are left out, such as logInfo, logInput or dialogIndex,
// but only where the word goes on in lower case: LoginValidator and SignInItem
// begin a new word. assignIn and designIndex are no "sign" of their own. "sso"
// counts where it starts a word, also in camel case such as GoogleSSO.
const signInName = /[Ll][Oo][Gg][-_ ]?([Ii][Nn](?!fo(?!rm)|dex|put|it(?!em)|ter(?!m)|sert|stan|stall|val|voc)|[Oo][Nn](?!ce|ly))|((?<!as|As|de|De)s|S)[Ii][Gg][Nn][-_ ]?([Ii][Nn](?!fo(?!rm)|dex|put|it(?!em)|ter(?!m)|sert|stan|stall|val|voc)|[Oo][Nn](?!ce|ly))|(?<![A-Za-z])[Ss][Ss][Oo]|Sso|(?<![A-Z])SSO/;
const securityName = /jwt|saml|oidc|passwd|passkey|secur|auth(?!or(?!i))|permission|forbidden|access.?(denied|control)|privilege|injection|xss|csrf|ssrf|traversal|crypt|certificate|signature|credential|password|secret|token(?!i[sz])|session.?(fixation|hijack)|saniti[sz]|deseriali[sz]|buffer.?overflow|out.?of.?bounds|segmentation|sigsegv/i;
const securityWords = /permission denied|access denied|unauthori[sz]ed|forbidden|sql syntax|sql injection|<script|\.\.[/\\]\.\.|certificate|invalid signature|signature verification|(invalid|expired|missing|wrong|incorrect) (token|credential|session|password)|csrf|cross-site|buffer[- _]?overflow/i;

// The message is read for this only and never written.
function looksLikeSecurity(error) {
  if (error.security === true) return true;
  const frames = Array.isArray(error.frames) ? error.frames : [];
  const names = [error.type, ...frames.flatMap((f) => [f?.file, f?.function])];
  return names.some((n) => [securityName, signInName].some((r) => r.test(String(n ?? '')))) || securityWords.test(String(error.message ?? ''));
}

// The type and the places. A line moves with every edit above it, so it counts
// only where no function is named.
export function fingerprint({ type, frames }) {
  const places = frames.map((f) => [f.file, f.function ?? f.line ?? null]);
  return createHash('sha256').update(JSON.stringify([type, places])).digest('hex');
}

// The error with the allowed fields only, or undefined when its type or every
// place is unusable.
export function allowed(error, tracker) {
  const type = clean(error?.type, typeShape, 100);
  const frames = (Array.isArray(error?.frames) ? error.frames : []).map(cleanFrame).filter(Boolean).slice(0, limits.frames);
  if (type === undefined || frames.length === 0) return undefined;
  const signal = {
    type,
    frames,
    version: clean(error.version, versionShape, 60),
    count: count(error.count),
    firstSeen: cleanTime(error.first_seen),
    lastSeen: cleanTime(error.last_seen),
    link: cleanLink(error.link, tracker),
    security: looksLikeSecurity(error),
  };
  return { ...signal, fingerprint: fingerprint(signal) };
}

function versionParts(version) {
  const [, release, pre] = /^v?([^-]+)(?:-(.*))?$/.exec(version);
  const numbers = release.split('.').map(Number);
  while (numbers.length < 3) numbers.push(0);
  return { numbers, pre: pre === undefined ? undefined : pre.split('.') };
}

/** Whether version a is later than version b, a pre-release before its release. */
export function later(a, b) {
  const x = versionParts(a);
  const y = versionParts(b);
  for (let i = 0; i < 3; i++) if (x.numbers[i] !== y.numbers[i]) return x.numbers[i] > y.numbers[i];
  if (x.pre === undefined || y.pre === undefined) return x.pre === undefined && y.pre !== undefined;
  return comparePre(x.pre, y.pre) > 0;
}

function comparePre(a, b) {
  for (let i = 0; i < Math.min(a.length, b.length); i++) {
    const order = a[i].localeCompare(b[i], 'en', { numeric: true });
    if (order !== 0) return order;
  }
  return a.length - b.length;
}

const mark = /^<!-- signal fingerprint=([0-9a-f]{64}) version=(\S*) -->\r?(\n|$)/;

/** The fingerprint and version of the first line of an issue, or undefined. */
export function readMark(body) {
  const found = mark.exec(body ?? '');
  return found ? { fingerprint: found[1], version: versionShape.test(found[2]) ? found[2] : undefined } : undefined;
}

// Whether the issues that exist with its fingerprint leave room for a new one.
function wanted(signal, issues) {
  return issues.every((issue) => {
    if (issue.state !== 'closed' || issue.state_reason !== 'completed') return false;
    return signal.version !== undefined && issue.version !== undefined && later(signal.version, issue.version);
  });
}

// One error per fingerprint: that of the latest version.
function once(signals) {
  const found = new Map();
  for (const signal of signals) {
    const known = found.get(signal.fingerprint);
    const newer = known && signal.version && (!known.version || later(signal.version, known.version));
    const security = signal.security || known?.security === true;
    found.set(signal.fingerprint, { ...(!known || newer ? signal : known), security });
  }
  return [...found.values()];
}

/**
 * The errors to write an issue for, the most frequent first. issues are the
 * signal issues there are, open and closed; isPrivate is whether the repository
 * is: a public one gets no error that looks like a security flaw.
 */
export function choose(signals, issues, isPrivate, now) {
  const today = now.toISOString().slice(0, 10);
  const open = issues.filter((i) => i.state === 'open').length;
  const createdToday = issues.filter((i) => i.created_at.slice(0, 10) === today).length;
  const room = Math.max(0, Math.min(limits.perDay - createdToday, limits.open - open));
  const candidates = once(signals).filter((s) => wanted(s, issues.filter((i) => i.fingerprint === s.fingerprint)));
  const written = candidates.filter((s) => isPrivate || !s.security);
  written.sort((a, b) => (b.count ?? 0) - (a.count ?? 0) || (b.lastSeen ?? '').localeCompare(a.lastSeen ?? ''));
  return { chosen: written.slice(0, room), withheld: candidates.length - written.length };
}

/** Title and body of the issue: the allowed fields and fixed words. */
export function issueText(signal) {
  const code = (value) => `\`${value}\``;
  const fields = [
    ['Type', code(signal.type)],
    ['Version', signal.version && code(signal.version)],
    ['Count', signal.count],
    ['First seen', signal.firstSeen],
    ['Last seen', signal.lastSeen],
    ['Report', signal.link],
  ].filter(([, value]) => value !== undefined);
  const places = signal.frames.map((f) =>
    [code(f.file), f.line !== undefined && `line ${f.line}`, f.function && `function ${code(f.function)}`].filter(Boolean).join(', '),
  );
  const body = [
    `<!-- signal fingerprint=${signal.fingerprint} version=${signal.version ?? ''} -->`,
    'An error from operation, written by a workflow. Nobody has accepted this text.',
    '',
    ...fields.map(([name, value]) => `- ${name}: ${value}`),
    '',
    'Places in the code, as the report orders them:',
    '',
    ...places.map((place) => `- ${place}`),
    '',
  ].join('\n');
  return { title: `Signal: ${signal.type} in ${signal.frames[0].file}`, body };
}
