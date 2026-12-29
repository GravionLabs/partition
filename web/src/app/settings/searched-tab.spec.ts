import type { HxSettingsView } from '@gravionlabs/helix-app';
import { searchedTab } from './searched-tab';

describe('the tab that the search of the settings names', () => {
  const id = 'workers/alice/mac/slots';
  const pages = { admin: false, workers: [{ id, title: 'alice / mac' }] };
  const view = (query: string) => ({ query: () => query }) as unknown as HxSettingsView;

  it('is that of the worker', () => {
    expect(searchedTab(id, view('schedule'), pages)).toBe('workers/alice/mac/schedule');
  });

  it('is none for a tab the person does not have, or a search for the worker only', () => {
    expect(searchedTab(id, view('token'), pages)).toBe('');
    expect(searchedTab(id, view('mac'), pages)).toBe('');
  });

  it('is none without a worker, a view or the pages', () => {
    expect(searchedTab('labels', view('schedule'), pages)).toBe('');
    expect(searchedTab(id, undefined, pages)).toBe('');
    expect(searchedTab(id, view('schedule'), null)).toBe('');
  });
});
