/** What the page of the workers says about versions and the update of the workers. */
import { runningTag } from './board-view';
import type { ReadWorker } from '../data/read';
import type {
  ReadPartitionUpdateRun,
  ReadStoppedUpdate,
  ReadUpdate,
  ReadVersions,
} from '../data/read-instance';

export interface UpdateTag {
  severity: 'info' | 'secondary' | 'success' | 'danger';
  icon: string;
  value: string;
}

/** The tag of where an update stands (docs/STYLEGUIDE.md, "States"). */
export const updateTags: Record<ReadUpdate['state'], UpdateTag> = {
  goes_on: runningTag,
  held: { severity: 'secondary', icon: 'pi pi-clock', value: 'Waiting' },
  stopped: { severity: 'secondary', icon: 'pi pi-stop-circle', value: 'Stopped' },
  done: { severity: 'success', icon: 'pi pi-check', value: 'Done' },
};

/** The tag of the update of partition itself. */
export const partitionTags: Record<ReadPartitionUpdateRun['state'], UpdateTag> = {
  goes_on: updateTags.goes_on,
  done: updateTags.done,
  failed: { severity: 'danger', icon: 'pi pi-times-circle', value: 'Failed' },
};

/** What each refusal of POST /v1/update-workers says to the person (docs/read.md). */
export const updateRefusals: Record<string, string> = {
  no_right: 'You may not start the update. It needs the admin role.',
  account_not_linked: 'Your account is not linked to a user, so it may not start the update.',
  no_release: 'The dispatcher is a build of its own without a release version.',
  release_withdrawn: 'The release of the dispatcher is withdrawn.',
  github_read_failed:
    'GitHub does not say whether the release of the dispatcher is withdrawn, so nothing was ' +
    'started. Try again later.',
  update_runs: 'An update of partition goes on. It asks the workers itself.',
};

/** What each refusal of POST /v1/check-update says to the person (docs/read.md). */
export const checkRefusals: Record<string, string> = {
  no_right: 'You may not check for updates. It needs the admin role.',
  account_not_linked: 'Your account is not linked to a user, so it may not check for updates.',
  no_release: 'The dispatcher is a build of its own without a release version.',
};

/** What each refusal of POST /v1/update-partition says to the person (docs/read.md). */
export const partitionRefusals: Record<string, string> = {
  no_right: 'You may not start the update. It needs the admin role.',
  account_not_linked: 'Your account is not linked to a user, so it may not start the update.',
  update_off: 'The web app may not update partition here. Run the command on server.',
  update_unsafe: 'This dispatcher cannot be updated from the web app. Run the command on server.',
  no_release: 'The dispatcher is a build of its own without a release version.',
  not_newest: 'This is not the release to update to any more. Nothing was started.',
  release_withdrawn: 'The release is withdrawn. Nothing was started.',
  not_signed: 'The release has no signature, so nothing shows who built it. Nothing was started.',
  github_read_failed: 'GitHub does not name the newest release, so nothing was started. Try again later.',
  update_runs: 'An update goes on already.',
  backup_runs: 'A backup of the database runs. Try again once it has ended.',
  restart_runs: 'The dispatcher restarts just now. Try again in a moment.',
  update_not_started: 'The update did not begin. Nothing was changed.',
};

const nameOf = (worker: { user: string; name: string }) => `${worker.user}/${worker.name}`;

/** Where the update stands, as a sentence. */
export function updateLine(update: ReadUpdate): string {
  const at = update.turn && nameOf(update.turn);
  switch (update.state) {
    case 'goes_on':
      return at
        ? `It is the turn of ${at}.`
        : 'None of the workers you see has its turn now. One that is switched off is asked once it ' +
            'registers again.';
    case 'held':
      return 'The dispatcher has another version, so it asks no worker.';
    case 'done':
      return 'Every worker that follows has the version.';
    case 'stopped':
      return stopLine(update);
  }
}

/** At which worker an update stopped, and why. */
export function stopLine(stopped: Pick<ReadStoppedUpdate, 'turn' | 'reason'>): string {
  if (stopped.turn) {
    return `It stopped at ${nameOf(stopped.turn)}: ${stopped.reason}`;
  }
  return stopped.reason
    ? `It stopped at a worker that is removed: ${stopped.reason}`
    : 'It stopped at a worker of another user.';
}

/** What the card of a worker says about its version beside the version of the dispatcher. */
export function versionLine(worker: ReadWorker, versions: ReadVersions): string {
  const own = versions.dispatcher_version;
  if (!own) {
    return '';
  }
  if (worker.version === own) {
    return 'the version of the dispatcher';
  }
  const lacking = versions.workers_update?.lacking.find(
    (l) => l.user === worker.user && l.name === worker.name,
  );
  return `not that of the dispatcher, ${own}${lacking ? `: ${lacking.reason}` : ''}`;
}
