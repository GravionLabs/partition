// The conformance profiles of OpenAI Symphony SPEC.md §17 as wrappers over `describe` (docs/conformance.md). The
// profile and what it depends on are part of the name, so every report shows them.
// The wrappers pass the callback of the caller through and choose between running and skipping: the rules for test files
// do not fit.
/* oxlint-disable vitest/valid-describe-callback, vitest/valid-title, vitest/no-conditional-tests, vitest/no-disabled-tests */
import { describe } from 'vitest';

type Suite = (name: string, tests: () => void) => void;

/** Deterministic and required: no network, clock or credential of the environment. */
export const core: Suite = (name, tests) => void describe(`[core] ${name}`, tests);

/** Required only while the optional `feature` is shipped. */
export const extension =
  (feature: string): Suite =>
  (name, tests) =>
    void describe(`[extension: ${feature}] ${name}`, tests);

/**
 * Real Integration: needs `requirement` from the environment. Runs only in `pnpm test:live` with `PARTITION_LIVE=1`;
 * everywhere else it is reported as skipped, never as passed. Belongs in a `*.live.test.ts` file.
 */
export const live =
  (requirement: string): Suite =>
  (name, tests) => {
    const enabled =
      process.env.PARTITION_TEST_MODE === 'live' && process.env.PARTITION_LIVE === '1';
    const title = `[live: ${requirement}] ${name}`;
    if (enabled) describe(title, tests);
    else describe.skip(`${title} (skipped: needs PARTITION_LIVE=1 and ${requirement})`, tests);
  };
