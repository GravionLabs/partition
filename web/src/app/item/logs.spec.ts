import { logSearch } from './logs';

describe('logSearch', () => {
  it('encodes the value and doubles a quote within it', () => {
    const link = logSearch('https://logs.example', 'item', "a'b/c d&e#1");
    const [address, filter] = link.split('?filter=');
    expect(address).toBe('https://logs.example/#/events');
    expect(filter).not.toMatch(/[ &#/]/);
    expect(decodeURIComponent(filter)).toBe("item = 'a''b/c d&e#1'");
  });
});
