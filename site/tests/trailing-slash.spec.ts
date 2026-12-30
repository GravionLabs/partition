import { describe, expect, it } from 'vitest';
import { slashlessTarget } from '../src/lib/trailing-slash.mts';

describe('the target of an address with a slash at its end', () => {
  it('leads a page to the address without the slash', () => {
    expect(slashlessTarget({ pathname: '/partition/overview/', search: '', hash: '' }, '/partition/')).toBe(
      '/partition/overview',
    );
  });

  it('keeps the query and the anchor', () => {
    expect(slashlessTarget({ pathname: '/partition/flow/', search: '?q=1', hash: '#claims' }, '/partition/')).toBe(
      '/partition/flow?q=1#claims',
    );
  });

  it('leaves the start page of the base alone', () => {
    expect(slashlessTarget({ pathname: '/partition/', search: '', hash: '' }, '/partition/')).toBeUndefined();
  });

  it('takes an unknown address to the same address without the slash, which is not redirected again', () => {
    const target = slashlessTarget({ pathname: '/partition/nope/', search: '', hash: '' }, '/partition/');
    expect(target).toBe('/partition/nope');
    expect(slashlessTarget({ pathname: target ?? '', search: '', hash: '' }, '/partition/')).toBeUndefined();
  });

  it('leaves an address without a slash at its end alone', () => {
    expect(slashlessTarget({ pathname: '/partition/overview', search: '', hash: '' }, '/partition/')).toBeUndefined();
  });

  it('works with the base /', () => {
    expect(slashlessTarget({ pathname: '/overview/', search: '', hash: '' }, '/')).toBe('/overview');
    expect(slashlessTarget({ pathname: '/', search: '', hash: '' }, '/')).toBeUndefined();
  });

  it('leaves an address outside the base alone', () => {
    expect(slashlessTarget({ pathname: '/other/overview/', search: '', hash: '' }, '/partition/')).toBeUndefined();
  });
});
