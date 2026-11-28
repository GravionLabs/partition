import { it } from 'vitest';
import { live } from '../../helpers/profiles.ts';

live('a sample service')('sample', () => {
  // oxlint-disable-next-line vitest/no-disabled-tests -- the case under test: a suite that only skips
  it.skip('reaches nothing', () => {});
});
