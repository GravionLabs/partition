import { chooseRegion, region, regionKey, storedRegion } from './region';

/** A storage of the browser; jsdom has none here. */
function storage(items = new Map<string, string>()): Map<string, string> {
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => items.get(key) ?? null,
    setItem: (key: string, value: string) => void items.set(key, value),
  });
  return items;
}

afterEach(() => {
  chooseRegion('auto');
  vi.unstubAllGlobals();
});

describe('the choice of the regional format', () => {
  it('is Automatic until a person chooses', () => {
    storage();

    expect(storedRegion()).toBe('auto');
  });

  it('is kept in the browser', () => {
    const items = storage();

    chooseRegion('de-CH');

    expect(region()).toBe('de-CH');
    expect(items.get(regionKey)).toBe('de-CH');
    // What a reload, also after a new sign-in, starts with.
    expect(storedRegion()).toBe('de-CH');
  });

  it('is Automatic with a stored value the app does not know', () => {
    storage(new Map([[regionKey, 'xx-XX']]));

    expect(storedRegion()).toBe('auto');
  });

  it('holds without access to the storage, and nothing fails', () => {
    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new DOMException('denied', 'SecurityError');
      },
      setItem: () => {
        throw new DOMException('full', 'QuotaExceededError');
      },
    });

    expect(storedRegion()).toBe('auto');
    chooseRegion('fr-FR');
    expect(region()).toBe('fr-FR');
  });
});
