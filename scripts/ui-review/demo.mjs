// A demo of its own for the review, started and removed as screenshots.sh does.
import { spawn, spawnSync } from 'node:child_process';
import { closeSync, existsSync, openSync } from 'node:fs';
import { createServer } from 'node:net';
import { join } from 'node:path';

export const CLOCK = '2026-01-15T14:00:00Z';

// Runs a program and gives its standard output; its standard error is shown.
export function run(command, args, options = {}, started = () => {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { stdio: ['ignore', 'pipe', 'inherit'], ...options });
    started(child);
    let out = '';
    child.stdout?.on('data', (data) => (out += data));
    child.on('error', reject);
    child.on('close', (code, signal) =>
      code === 0 ? resolve(out) : reject(new Error(`${command} ${args[0]} ended with ${signal ?? code}`)),
    );
  });
}

// Waits for the turn of the heavy tests of this machine, as screenshots.sh
// does. The lock lasts as long as this process keeps the file open.
export function takeTurn(repo) {
  if (process.env.PARTITION_TURN_HELD) return;
  const file = process.env.PARTITION_TURN_FILE || '/tmp/partition-deploy.lock';
  if (!existsSync(file)) {
    const mask = process.umask(0);
    closeSync(openSync(file, 'a', 0o666));
    process.umask(mask);
  }
  const turn = openSync(file, 'r');
  const result = spawnSync('go', ['run', './scripts/turn', file, `ui-review.mjs, process ${process.pid} in ${repo}`], {
    cwd: repo,
    stdio: [turn, 'inherit', 'inherit'],
  });
  if (result.status !== 0) throw new Error('could not take the turn of the heavy tests');
}

function freePort() {
  return new Promise((resolve, reject) => {
    const server = createServer();
    server.on('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const { port } = server.address();
      server.close(() => resolve(port));
    });
  });
}

// Starts a demo in a project of its own on a free port. stop removes it, and is
// there before the start, so that a failed start is removed too.
export async function newDemo(repo) {
  if (spawnSync('docker', ['compose', 'version']).status !== 0 || spawnSync('docker', ['info']).status !== 0) {
    throw new Error('Docker with Compose is not available');
  }
  const project = `partition-ui-review-${process.pid}-${Math.floor(Math.random() * 1e5)}`;
  const env = { ...process.env, PARTITION_DEMO_PROJECT: project, PARTITION_DEMO_PORT: String(await freePort()), PARTITION_DEMO_CLOCK: CLOCK };
  // A name of its own, so that the image of a demo of a person stays.
  const built = env.PARTITION_DEMO_IMAGE ? '' : `${project}:local`;
  if (built) env.PARTITION_DEMO_BUILD_TAG = built;
  const demo = join(repo, 'scripts/demo.sh');
  const compose = (...args) => ['bash', [demo, ...args], { env: { ...env, PARTITION_DEMO_IMAGE: env.PARTITION_DEMO_IMAGE || built } }];

  return {
    // The process of a start that runs, to end it on a signal.
    starting: undefined,
    async start() {
      // Its own process group, so that a stop of the review ends it whole.
      const out = await run('bash', [demo], { env, detached: true }, (child) => (this.starting = child));
      this.starting = undefined;
      const value = (name) => out.match(new RegExp(`^ *${name}: *(.*)$`, 'm'))?.[1];
      return { address: value('Address'), user: value('User'), password: value('Password') };
    },
    // Gives the account of the demo the role of an admin, for its next sign-in.
    async makeAdmin() {
      const script = `set -euo pipefail
        config=$(mktemp)
        trap 'rm -f "$config"' EXIT
        export KC_CLI_PASSWORD=$(cat /demo/secrets/keycloak-admin)
        kc() { /opt/keycloak/bin/kcadm.sh "$@" --config "$config"; }
        kc config credentials --server http://localhost:8080 --realm master --user partition-bootstrap-admin
        kc add-roles -r partition --uusername demo --rolename partition-admin`;
      const [command, args, options] = compose('exec', '-T', 'keycloak', 'bash', '-c', script);
      await run(command, args, options);
    },
    stop() {
      const [command, args, options] = compose('down', '--volumes', '--timeout', '5');
      const removal = spawnSync(command, args, { ...options, encoding: 'utf8' });
      if (built) spawnSync('docker', ['image', 'rm', '--force', built]);
      if (removal.status !== 0) {
        throw new Error(`could not remove the project ${project}: ${removal.stderr}`);
      }
    },
  };
}
