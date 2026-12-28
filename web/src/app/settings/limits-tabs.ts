/** Which tab of the pages of the limits an address names, and the address of a tab. */

/** A tab in an address: the name of its subject without the kind, such as `standard`. */
const slugOf = (subject: string) => subject.replace(/^(flow|task):/, '');

/** The subject the address names; the first for a name that is not there, `''` without any. */
export const subjectTab = (subjects: readonly string[], named: string): string =>
  subjects.find((s) => slugOf(s) === named) ?? subjects[0] ?? '';

/** The address of a tab below `/settings`. */
export const tabAddress = (page: string, subject: string): string =>
  subject ? `${page}/${slugOf(subject)}` : page;

/** What an address below `/settings` names on this page; null when it is of another page. */
export function namedOn(page: string, address: string): string | null {
  if (address === page) {
    return '';
  }
  return address.startsWith(`${page}/`) ? address.slice(page.length + 1) : null;
}

/** The page of the view an address is on: that of a tab of the limits is its page. */
export const viewPage = (address: string): string =>
  /^(flows|tasks)\//.exec(address)?.[1] ?? address;
