// What opens a dialog on a page of scripts/screenshots.sh: a key, or clicks one
// after another, each on the element of that role (a button by default) with
// that name. path is where to click, when it is not on the page itself; admin marks what
// only an admin has. The dialogs that are pictures of their own there, such as
// intake-handover, need no entry. A test holds each page named here to that
// list.
export const dialogs = [
  { page: 'control-room', name: 'pause', clicks: [{ name: /^Pause( new work)?$/ }] },
  { page: 'control-room', name: 'shortcuts', key: '?' },
  { page: 'item-handed-over', name: 'give-back', clicks: [{ name: /^Give back to partition$/ }] },
  { page: 'tasks', name: 'dismiss', clicks: [{ name: /^Dismiss/ }] },
  { page: 'settings-workers', name: 'add-worker', admin: true, path: '/settings/workers', clicks: [{ name: /^Add worker$/ }] },
  { page: 'settings-worker', name: 'new-token', admin: true, clicks: [{ role: 'tab', name: /token/i }, { name: /^New token$/ }] },
  { page: 'settings-worker', name: 'remove-worker', admin: true, clicks: [{ role: 'tab', name: /token/i }, { name: /^Remove worker$/ }] },
];
