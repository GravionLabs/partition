import { namedOn, subjectTab, tabAddress, viewPage } from './limits-tabs';

describe('the tabs of the pages of the limits', () => {
  const flows = ['flow:standard', 'flow:other'];
  const tasks = ['task:observe', 'backup'];

  it('shows the tab the address names', () => {
    expect(subjectTab(flows, 'other')).toBe('flow:other');
    expect(subjectTab(tasks, 'backup')).toBe('backup');
    expect(subjectTab(tasks, 'observe')).toBe('task:observe');
  });

  it('shows the first tab for a name that is not there', () => {
    expect(subjectTab(flows, 'gone')).toBe('flow:standard');
    expect(subjectTab(flows, '')).toBe('flow:standard');
    expect(subjectTab([], 'other')).toBe('');
  });

  it('names a tab in an address and reads it back', () => {
    expect(tabAddress('flows', 'flow:other')).toBe('flows/other');
    expect(tabAddress('tasks', 'backup')).toBe('tasks/backup');
    expect(tabAddress('flows', '')).toBe('flows');
    expect(namedOn('flows', 'flows/other')).toBe('other');
    expect(namedOn('flows', 'flows')).toBe('');
    expect(namedOn('flows', 'tasks/observe')).toBeNull();
    expect(namedOn('tasks', 'labels')).toBeNull();
  });

  it('keeps the page of the view for the address of a tab', () => {
    expect(viewPage('flows/other')).toBe('flows');
    expect(viewPage('tasks/backup')).toBe('tasks');
    expect(viewPage('workers/demo/atlas/schedule')).toBe('workers/demo/atlas/schedule');
    expect(viewPage('labels')).toBe('labels');
  });
});
