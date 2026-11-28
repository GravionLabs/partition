import { VERSION } from '../src/index.ts';
import manifest from '../package.json' with { type: 'json' };

describe('skeleton', () => {
  it('exports the version of the manifest', () => {
    expect(VERSION).toBe(manifest.version);
  });
});
