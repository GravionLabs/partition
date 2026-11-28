import { expect, it } from 'vitest';
import { live } from '../../helpers/profiles.ts';

live('a sample service')('sample', () => {
  it('reaches the service', () => {
    expect(process.env.PARTITION_LIVE).toBe('1');
  });
});
