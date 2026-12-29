import { namedOn, subjectTab } from './limits-tabs';
import { tabFor, tabsFor, tabWords, workerBase, workerPageId, workerViewPage } from './worker-tabs';

describe('the tabs of the page of a worker', () => {
  const ids = (admin: boolean) => tabsFor(admin).map((t) => t.id);
  const shown = (address: string, admin = true) =>
    subjectTab(ids(admin), namedOn(workerBase('alice', 'mac'), address) ?? '');

  it('has the tab of the token for an admin only', () => {
    expect(ids(true)).toEqual(['slots', 'settings', 'models', 'schedule', 'token']);
    expect(ids(false)).toEqual(['slots', 'settings', 'models', 'schedule']);
  });

  it('opens the tab the address names, also that of the addresses of before', () => {
    expect(shown('workers/alice/mac/schedule')).toBe('schedule');
    expect(shown('workers/alice/mac/models')).toBe('models');
    expect(shown('workers/alice/mac/token')).toBe('token');
  });

  it('opens the first tab for a name that is not there', () => {
    expect(shown('workers/alice/mac/gone')).toBe('slots');
    expect(shown('workers/alice/mac/token', false)).toBe('slots');
  });

  it('is one page of the view for every tab, also with a dot in the name', () => {
    expect(workerPageId('alice', 'mac.lan')).toBe('workers/alice/mac.lan/slots');
    expect(workerViewPage('workers/alice/mac.lan/schedule')).toBe('workers/alice/mac.lan/slots');
    expect(workerViewPage('flows/standard')).toBe('flows/standard');
    expect(workerViewPage('workers')).toBe('workers');
  });

  it('finds each tab by its words, but not by the name of the worker', () => {
    const find = (query: string) => tabFor(query, 'alice / mac', tabsFor(true));
    expect(find('slots')).toBe('slots');
    expect(find('Settings')).toBe('settings');
    expect(find('mac models')).toBe('models');
    expect(find('schedule')).toBe('schedule');
    expect(find('token')).toBe('token');
    expect(find('alice mac')).toBe('');
    expect(find('nothing')).toBe('');
    expect(tabFor('token', 'alice / mac', tabsFor(false))).toBe('');
    expect(tabWords(tabsFor(false))).not.toContain('Token');
  });
});
