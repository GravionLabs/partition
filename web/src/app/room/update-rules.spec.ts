import type { ReadWorker } from '../data/read';
import type { ReadUpdate, ReadVersions } from '../data/read-instance';
import { updateLine, versionLine } from './update-rules';

const update = (more: Partial<ReadUpdate>): ReadUpdate => ({
  version: '1.1.0',
  by: 'alice',
  since: '2026-12-22T09:00:00Z',
  state: 'goes_on',
  stopped: false,
  lacking: [],
  ...more,
});
const turn = { user: 'alice', name: 'mac' };

describe('the line of an update', () => {
  it.each<[string, Partial<ReadUpdate>, string]>([
    ['whose turn it is', { turn }, 'It is the turn of alice/mac.'],
    ['that nobody has a turn', {}, 'None of the workers you see has its turn now.'],
    ['that all have it', { state: 'done' }, 'Every worker that follows has the version.'],
    ['that nobody is asked', { state: 'held' }, 'The dispatcher has another version'],
    [
      'where and why it stopped',
      { state: 'stopped', turn, reason: 'no network' },
      'It stopped at alice/mac: no network',
    ],
    [
      'why it stopped at a worker that is gone',
      { state: 'stopped', reason: 'no network' },
      'It stopped at a worker that is removed: no network',
    ],
    ['no reason of another user', { state: 'stopped' }, 'It stopped at a worker of another user.'],
  ])('says %s', (_, more, line) => {
    expect(updateLine(update(more))).toContain(line);
  });
});

describe('the version of a worker', () => {
  const worker = (version?: string) => ({ ...turn, version }) as ReadWorker;
  const versions: ReadVersions = {
    dispatcher_version: '1.1.0',
    workers_update: {
      offered: true,
      lacking: [
        { user: 'bob', name: 'mac', reason: 'of another', asked: true },
        { ...turn, reason: 'it waits for its turn', asked: true },
      ],
    },
  };

  it.each([
    ['1.1.0', versions, 'the version of the dispatcher'],
    ['1.0.0', versions, 'not that of the dispatcher, 1.1.0: it waits for its turn'],
    [undefined, versions, 'not that of the dispatcher, 1.1.0: it waits for its turn'],
    ['1.0.0', { dispatcher_version: '1.1.0' }, 'not that of the dispatcher, 1.1.0'],
    ['1.0.0', {}, ''],
  ])('%s is compared with the dispatcher', (version, of, line) => {
    expect(versionLine(worker(version), of)).toBe(line);
  });
});
