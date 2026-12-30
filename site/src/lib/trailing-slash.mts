/** The parts of the browser location that the address of a page is made of. */
export interface Location {
  pathname: string;
  search: string;
  hash: string;
}

/**
 * The address without the slashes at the end of its path, with the query and the anchor kept, or
 * `undefined` when the address is already canonical: a path without a slash at its end, the start
 * page of the base, and an address outside the base. The site publishes `overview.html` as
 * `/overview`, so a slash at the end answers 404 on GitHub Pages; the target has no slash, so the
 * page for an unknown address does not redirect again.
 */
export function slashlessTarget(location: Location, base: string): string | undefined {
  const { pathname, search, hash } = location;
  if (!pathname.endsWith('/')) return undefined;
  const prefix = base.replace(/\/$/, '');
  const path = pathname.replace(/\/+$/, '');
  if (path === '' || path === prefix) return undefined;
  if (prefix !== '' && !path.startsWith(`${prefix}/`)) return undefined;
  return `${path}${search}${hash}`;
}
