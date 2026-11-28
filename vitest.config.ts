import { defineConfig, type ViteUserConfig } from 'vitest/config';
import type { Reporter } from 'vitest/node';

/** Fails a live run in which no test passed: `passWithNoTests` does not cover suites that are all skipped. */
const somethingPassed: Reporter = {
  onTestRunEnd(modules) {
    if (modules.some((module) => !module.children.allTests('passed').next().done)) return;
    console.error('no live test passed: a live run cannot pass empty');
    process.exitCode = 1;
  },
};

/**
 * The profiles of docs/conformance.md for the tests under `dir`. The default mode runs Core and Extension and reports
 * the live tests as skipped; `live` mode runs only the `*.live.test.ts` files and fails without `PARTITION_LIVE=1`,
 * when there is no such file and when no test of them passed.
 */
export function profileConfig(mode: string, dir: string): ViteUserConfig {
  const live = mode === 'live';
  if (live && process.env.PARTITION_LIVE !== '1')
    throw new Error('live tests need PARTITION_LIVE=1: PARTITION_LIVE=1 pnpm test:live');
  return {
    test: {
      globals: true,
      environment: 'node',
      env: { PARTITION_TEST_MODE: mode },
      include: [live ? `${dir}/**/*.live.test.ts` : `${dir}/**/*.test.ts`],
      // Fixtures are input of tests, not tests; a configuration for a fixture folder names it as `dir`.
      exclude: ['**/node_modules/**', ...(dir === 'test' ? ['test/fixtures/**'] : [])],
      passWithNoTests: false,
      ...(live && { reporters: ['default', somethingPassed] }),
    },
  };
}

export default defineConfig(({ mode }) => profileConfig(mode, 'test'));
