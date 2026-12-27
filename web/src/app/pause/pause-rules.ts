export const unknownOutcome = 'it is not known whether the change was made. The state is read anew.';

/** What each refusal of POST /v1/pause and /v1/unpause says to the person (docs/read.md). */
export const pauseRefusals: Record<string, string> = {
  no_right:
    'You may not do this. The instance needs the admin role; a repository also takes the ' +
    'operator role of its user.',
  account_not_linked: 'Your account is not linked to a user, so it may not pause or unpause.',
  no_repo: 'This repository is granted to no user, so it cannot be paused.',
  invalid: 'The dispatcher could not read the request. Reload the page and try again.',
  too_large: 'The request is too large. Give a shorter reason.',
};

export type Kind = 'new_items' | 'all';

/** What a pause stops, the milder one first. */
export const kinds: { value: Kind; label: string; says: string }[] = [
  {
    value: 'new_items',
    label: 'New items only',
    says: 'No new item starts. Items in work go on: reviews, fixes and merges.',
  },
  {
    value: 'all',
    label: 'Everything',
    says: 'No new session starts and nothing is merged. Sessions that run go on.',
  },
];

/** What is said when the dispatcher answers a pause or an unpause with an error. */
export function refusal(verb: 'pause' | 'unpause', status: number, code?: string): string {
  if (code && Object.hasOwn(pauseRefusals, code)) {
    return pauseRefusals[code];
  }
  if (status >= 500) {
    return `The dispatcher failed, so ${unknownOutcome}`;
  }
  const why = code ? `, code ${code}` : '';
  return `The dispatcher refused the ${verb} (status ${status}${why}).`;
}
