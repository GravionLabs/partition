/**
 * The pages of the navigation: the frame builds its entries from them, the palette and the shortcuts
 * go to them. `key` is the second key of the shortcut that starts with `g`.
 */
export const pages = [
  { label: 'Control room', icon: 'pi pi-home', url: '/', key: 'c' },
  { label: 'Board', icon: 'pi pi-objects-column', url: '/board', key: 'b' },
  { label: 'Intake', icon: 'pi pi-inbox', url: '/intake', key: 'n' },
  { label: 'Items', icon: 'pi pi-list', url: '/items', key: 'i' },
  { label: 'Releases', icon: 'pi pi-tag', url: '/releases', key: 'r' },
  { label: 'Flows', icon: 'pi pi-sitemap', url: '/flows', key: 'f' },
  { label: 'Tasks', icon: 'pi pi-bolt', url: '/tasks', key: 't' },
  { label: 'Workers', icon: 'pi pi-server', url: '/workers', key: 'w' },
  { label: 'Dashboard', icon: 'pi pi-chart-line', url: '/dashboard', key: 'd' },
  { label: 'Settings', icon: 'pi pi-cog', url: '/settings', key: 's' },
] as const;
