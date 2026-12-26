/**
 * The pages of the navigation: the frame builds its entries from them, the palette and the shortcuts
 * go to them. `key` is the second key of the shortcut that starts with `g`, `section` the section of
 * the navigation the entry is in, `''` for one that stands alone.
 */
export const pages = [
  { label: 'Control room', icon: 'pi pi-home', url: '/', key: 'c', section: '' },
  { label: 'Board', icon: 'pi pi-objects-column', url: '/board', key: 'b', section: 'Work' },
  { label: 'Intake', icon: 'pi pi-inbox', url: '/intake', key: 'n', section: 'Work' },
  { label: 'Items', icon: 'pi pi-list', url: '/items', key: 'i', section: 'Work' },
  { label: 'Releases', icon: 'pi pi-tag', url: '/releases', key: 'r', section: 'Work' },
  { label: 'Flows', icon: 'pi pi-sitemap', url: '/flows', key: 'f', section: 'Factory' },
  { label: 'Tasks', icon: 'pi pi-bolt', url: '/tasks', key: 't', section: 'Factory' },
  { label: 'Workers', icon: 'pi pi-server', url: '/workers', key: 'w', section: 'Factory' },
  { label: 'Dashboard', icon: 'pi pi-chart-line', url: '/dashboard', key: 'd', section: 'Insight' },
  { label: 'Settings', icon: 'pi pi-cog', url: '/settings', key: 's', section: '' },
] as const;
