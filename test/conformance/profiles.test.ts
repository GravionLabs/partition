// Proves the profile rules with a child Vitest run on `test/fixtures/conformance/`.
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { expect, it } from 'vitest';
import { core } from '../helpers/profiles.ts';

const root = fileURLToPath(new URL('../../', import.meta.url));

function run(
  mode: 'test' | 'live',
  enabled: boolean,
  fixture = 'conformance',
  reporter = ['--reporter=json'],
) {
  const env = Object.fromEntries(
    Object.entries(process.env).filter(
      ([name]) => !/^(VITEST|PARTITION_LIVE$|MODE$|NODE_ENV$)/.test(name),
    ),
  );
  const child = spawnSync(
    process.execPath,
    [
      'node_modules/vitest/vitest.mjs',
      'run',
      '--config',
      `test/fixtures/${fixture}/vitest.config.ts`,
      ...reporter,
      ...(mode === 'live' ? ['--mode', 'live'] : []),
    ],
    { cwd: root, encoding: 'utf8', env: { ...env, ...(enabled ? { PARTITION_LIVE: '1' } : {}) } },
  );
  return { status: child.status, stdout: child.stdout, stderr: child.stderr };
}

function tests(stdout: string): { fullName: string; status: string }[] {
  const report = JSON.parse(stdout) as {
    testResults: { assertionResults: { fullName: string; status: string }[] }[];
  };
  return report.testResults.flatMap((file) => file.assertionResults);
}

core('conformance profiles', () => {
  it.each([
    ['without the variable', 'test', false],
    ['in the default mode even with the variable', 'test', true],
  ] as const)('reports a live test as skipped %s', (_case, mode, enabled) => {
    const { status, stdout } = run(mode, enabled);
    expect(status).toBe(0);
    expect(tests(stdout)).toEqual([
      expect.objectContaining({
        fullName: expect.stringContaining('needs PARTITION_LIVE=1 and a sample service'),
        status: 'skipped',
      }),
    ]);
  });

  it('runs a live test in live mode with PARTITION_LIVE=1', () => {
    const { status, stdout } = run('live', true);
    expect(status).toBe(0);
    expect(tests(stdout)).toEqual([
      expect.objectContaining({
        fullName: expect.stringContaining('[live: a sample service]'),
        status: 'passed',
      }),
    ]);
  });

  it('fails in live mode without the variable', () => {
    const { status, stdout, stderr } = run('live', false);
    expect(status).not.toBe(0);
    expect(stdout + stderr).toContain('live tests need PARTITION_LIVE=1');
  });

  it('fails in live mode when no live test passes', () => {
    // without `--reporter`, which would replace the reporters of the configuration
    const { status, stderr } = run('live', true, 'conformance-skipped', []);
    expect(status).not.toBe(0);
    expect(stderr).toContain('no live test passed');
  });
});
