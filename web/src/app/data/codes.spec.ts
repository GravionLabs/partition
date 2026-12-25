// Holds the sentences of the app to the codes of the dispatcher: why a job waits, why a merge is
// refused and why a write is refused. A new code of the Go side without a sentence fails here.
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { giveBackRefusals } from '../item/give-back';
import { refusals as takeOverRefusals } from '../item/hand-over';
import { priorityRefusals } from '../item/priority';
import { mergeRefusals } from '../room/reason';
import { waitReason } from '../room/view';
import { limitRefusals } from '../settings/limit-form';
import { notListed } from '../settings/repository-add-form';
import { refusals as settingRefusals } from '../settings/setting-save';
import { workerRefusals } from '../settings/workers';

// `ng test` runs in web/.
const root = resolve(process.cwd(), '..');
const read = (file: string) => readFileSync(resolve(root, file), 'utf8');
const goFiles = (folder: string) =>
  readdirSync(resolve(root, folder))
    .filter((file) => file.endsWith('.go') && !file.endsWith('_test.go'))
    .map((file) => `${folder}/${file}`);

/** The string constants of a folder whose names match, by name. */
function constants(folder: string, name: string): Map<string, string> {
  const found = new Map<string, string>();
  const declared = new RegExp(`^(?:const|\\t)\\s*(${name})\\s*=\\s*"(\\w+)"`, 'gm');
  for (const file of goFiles(folder)) {
    for (const [, constant, value] of read(file).matchAll(declared)) {
      found.set(constant, value);
    }
  }
  return found;
}

const protocolCodes = constants('internal/protocol', 'Refused\\w+');

/** The text of a function of a Go file as gofmt writes it, or of the whole file. */
function goSource(where: string): string {
  const [file, name] = where.split(':');
  const source = read(`internal/dispatcher/${file}`);
  if (!name) {
    return source;
  }
  const body = new RegExp(`^func (?:\\([^)]*\\) )?${name}\\b[\\s\\S]*?^}`, 'm').exec(source);
  expect(body, `no function ${name} in ${file}`).not.toBeNull();
  return body![0];
}

/** The codes a part of the dispatcher refuses with. */
function codesOf(where: string): string[] {
  const source = goSource(where);
  const named = [...source.matchAll(/protocol\.(Refused\w+)/g)].map(([, constant]) => {
    expect(protocolCodes.has(constant), `protocol.${constant} has no value`).toBe(true);
    return protocolCodes.get(constant)!;
  });
  const written = [...source.matchAll(/refuse\((?:http\.\w+|status), "(\w+)"/g)].map(([, c]) => c);
  return [...named, ...written];
}

interface Write {
  /** The functions, or whole files, of internal/dispatcher that refuse it. */
  from: string[];
  /** The component that says what was refused. */
  app: string;
  sentences: Record<string, string>;
}

const writes: Record<string, Write> = {
  '/v1/take-over': {
    from: [
      'takeover.go:takeOverHandler',
      'take.go:take',
      'take.go:mayTake',
      'take.go:goesOn',
      'take.go:errTakenOver',
    ],
    app: 'item/hand-over.ts',
    sentences: takeOverRefusals,
  },
  '/v1/give-back': {
    from: ['webwrites.go:giveBackHandler', 'webwrites.go:decodeBody', 'resume.go'],
    app: 'item/give-back.ts',
    sentences: giveBackRefusals,
  },
  '/v1/priority': {
    from: ['webwrites.go:priorityHandler', 'webwrites.go:decodeBody'],
    app: 'item/priority.ts',
    sentences: priorityRefusals,
  },
  '/v1/slots': {
    from: ['webwrites.go:slotsHandler', 'webwrites.go:decodeBody'],
    app: 'settings/limit-form.ts',
    sentences: limitRefusals,
  },
  '/v1/settings': {
    from: ['settings.go:changeSettingHandler', 'settings.go:changeRepositorySetting'],
    app: 'settings/setting-save.ts',
    sentences: settingRefusals,
  },
  '/v1/workers': {
    from: ['webworkers.go:workerHandler', 'webwrites.go:decodeBody'],
    app: 'settings/workers.ts',
    sentences: workerRefusals,
  },
  // A read that is refused in words too.
  '/v1/github/repositories': {
    from: ['reachable.go:repositoriesHandler'],
    app: 'settings/repository-add-form.ts',
    sentences: notListed,
  },
};

/**
 * Codes without an entry in the sentences, and the code of the component that answers them. The
 * app builds its requests itself, so `invalid` and `too_large` are a fault of the app, and the
 * sentence that names the status does for them.
 */
const branches: Record<string, (app: string) => string> = {
  invalid: (app) =>
    app.endsWith('repository-add-form.ts')
      ? 'answered with status'
      : app.endsWith('hand-over.ts')
        ? 'refused the take-over (status'
        : app.endsWith('give-back.ts')
          ? 'refused the give-back (status'
          : 'refused the change (status',
  too_large: (app) => branches['invalid'](app),
  no_item: () => 'response.status === 404',
  invalid_value: () => "error === 'invalid_value'",
  changed_since: () => 'response.status === 409 && body.setting',
  worker_exists: () => "error === 'worker_exists'",
  no_user: () => "error === 'no_user'",
  running_sessions: () => "error === 'running_sessions'",
};

/** Refusals of writes the app does not send. */
const notSent: string[] = [];

describe('the codes of the dispatcher', () => {
  const waits = constants('internal/protocol', 'Wait[A-Z]\\w*');

  it.each([...waits.values()])('says why a job waits for %s', (reason) => {
    const sentence = waitReason({ reason });
    expect(sentence).not.toBe(reason);
    expect(sentence).not.toBe('No reason is known.');
  });

  const merges = [
    ...constants('internal/flow', 'Refused\\w+').values(),
    ...[...read('internal/dispatcher/reactor.go').matchAll(/refuse\("(\w+)"\)/g)].map(([, c]) => c),
  ];

  it.each([...new Set(merges)])('says why a merge is refused with %s', (code) => {
    expect(Object.keys(mergeRefusals)).toContain(code);
  });

  it.each(Object.entries(writes))('has a sentence for every refusal of %s', (_, write) => {
    // Every request of a person is refused for an account without a link.
    const codes = new Set(['account_not_linked', ...write.from.flatMap(codesOf)]);
    const app = read(`web/src/app/${write.app}`);
    const without = [...codes].filter(
      (code) =>
        !Object.hasOwn(write.sentences, code) &&
        !(Object.hasOwn(branches, code) && app.includes(branches[code](write.app))),
    );
    expect(without).toEqual([]);
  });

  it('knows every refusal of the protocol and every file that refuses', () => {
    // Found, or the checks above would hold nothing.
    expect(waits.size).toBeGreaterThan(5);
    expect(merges).toContain('gates');
    const listed = Object.values(writes).flatMap((w) => w.from);
    const sent = new Set(listed.flatMap(codesOf));
    expect([...protocolCodes.values()].filter((c) => !sent.has(c) && !notSent.includes(c))).toEqual(
      [],
    );
    const files = new Set(listed.map((where) => where.split(':')[0]));
    const refusing = goFiles('internal/dispatcher')
      .filter((file) => read(file).includes('protocol.Refused'))
      .map((file) => file.split('/').pop()!);
    expect(refusing.filter((file) => !files.has(file))).toEqual([]);
  });
});
