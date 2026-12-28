import { clockOf, endOf, numberOf, textOf, timeOf, zoneOptions } from './controls';

describe('the values of the controls', () => {
  it('keeps an empty number empty, and never 0', () => {
    expect([numberOf(''), numberOf('  '), numberOf('0'), numberOf('12.5')]).toEqual([
      null,
      null,
      0,
      12.5,
    ]);
    expect([textOf(null), textOf(0)]).toEqual(['', '0']);
  });

  it('shows and reads a time, with 24:00 as the midnight that ends a day', () => {
    expect([clockOf(timeOf('07:05')), clockOf(timeOf('')), clockOf(null)]).toEqual([
      '07:05',
      '',
      '',
    ]);
    expect(timeOf('07:05')).toBe(timeOf('07:05'));
    expect([endOf(timeOf('24:00')), endOf(timeOf('00:00')), endOf(timeOf('06:00'))]).toEqual([
      '24:00',
      '24:00',
      '06:00',
    ]);
  });

  it('offers a zone that is set also when the browser does not list it', () => {
    expect(zoneOptions('Mars/Base')[0]).toEqual({ value: 'Mars/Base', label: 'Mars/Base' });
    expect(zoneOptions('').map((o) => o.value)).toContain('UTC');
  });
});
