#!/usr/bin/env node
// Takes and measures the pages of the web app, from a demo of its own, for a
// review (.agents/skills/ui-review/SKILL.md). It is no part of the gate or of
// CI.
// Usage: ui-review.mjs [<page>...]
//        ui-review.mjs --list
// The pages are those of screenshots.sh. Each is taken light and dark, at 1440
// and 400 px, as an operator and as an admin, also with its dialogs open
// (ui-review/dialogs.mjs). The pictures and measurements.json go to a folder
// outside the tree: PARTITION_UI_REVIEW_DIR, or a new one below the temporary
// folder. The demo is removed at the end, also when the run fails.
// Needs what screenshots.sh needs, and `npm ci` in web/.
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { dirname, join, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

import { CLOCK, newDemo, run, takeTurn } from './ui-review/demo.mjs';
import { dialogs } from './ui-review/dialogs.mjs';
import { takeViews } from './ui-review/views.mjs';

const repo = resolve(dirname(fileURLToPath(import.meta.url)), '..');

// screenshots.sh has the list: it answers a name that is none with it.
function pageNames() {
  const asked = spawnSync('bash', [join(repo, 'scripts/screenshots.sh'), 'help'], { encoding: 'utf8' });
  const names = asked.stderr?.match(/the pages are: (.*)$/m)?.[1].split(' ');
  if (!names) throw new Error(`screenshots.sh did not name its pages: ${asked.stderr}`);
  return names;
}

function outputFolder() {
  const named = process.env.PARTITION_UI_REVIEW_DIR;
  if (!named) return mkdtempSync(join(tmpdir(), 'partition-ui-review-'));
  mkdirSync(named, { recursive: true });
  const inTree = relative(realpathSync(repo), realpathSync(named));
  if (inTree !== '..' && !inTree.startsWith('..' + sep)) {
    throw new Error(`PARTITION_UI_REVIEW_DIR is in the tree of the repository: ${named}`);
  }
  return resolve(named);
}

function findChrome() {
  if (process.env.PARTITION_CHROME) return process.env.PARTITION_CHROME;
  for (const name of ['google-chrome', 'chromium', 'chromium-browser']) {
    const found = spawnSync('bash', ['-c', `command -v ${name}`], { encoding: 'utf8' });
    if (found.status === 0) return found.stdout.trim();
  }
  throw new Error('no Chrome on the PATH; name one with PARTITION_CHROME');
}

function webDependencies() {
  const require = createRequire(join(repo, 'web/package.json'));
  try {
    return { chromium: require('playwright-core').chromium, axe: readFileSync(require.resolve('axe-core/axe.min.js'), 'utf8') };
  } catch {
    throw new Error('playwright-core and axe-core are needed: npm ci in web/');
  }
}

// The pages with their paths and what says that their data is there, as the
// picture test of deploy/ has them.
async function readSetup() {
  const folder = mkdtempSync(join(tmpdir(), 'partition-ui-review-setup-'));
  try {
    const file = join(folder, 'setup.json');
    await run('go', ['test', '-count=1', '-run', '^TestWriteUIReviewPages$', './deploy'], {
      cwd: repo,
      stdio: ['ignore', 2, 2],
      env: { ...process.env, PARTITION_UI_REVIEW_PAGES: file, PARTITION_UI_REVIEW_CLOCK: CLOCK },
    });
    return JSON.parse(readFileSync(file, 'utf8'));
  } finally {
    rmSync(folder, { recursive: true, force: true });
  }
}

async function review(asked) {
  const { chromium, axe } = webDependencies();
  const chrome = findChrome();
  const out = outputFolder();
  takeTurn(repo);
  const setup = await readSetup();
  const pages = setup.pages.filter((page) => asked.length === 0 || asked.includes(page.name));

  const demo = await newDemo(repo);
  let browser;
  let removed = false;
  const remove = async () => {
    if (removed) return;
    removed = true;
    await browser?.close().catch(() => {});
    demo.stop();
  };
  for (const [signal, status] of [['SIGINT', 130], ['SIGTERM', 143]]) {
    process.once(signal, () => {
      if (demo.starting?.pid) {
        try {
          process.kill(-demo.starting.pid, 'SIGTERM');
        } catch {
          // It has ended.
        }
      }
      remove().finally(() => process.exit(status));
    });
  }

  try {
    const login = await demo.start();
    const began = Date.now();
    browser = await chromium.launch({ executablePath: chrome, handleSIGINT: false, handleSIGTERM: false });
    const options = { setup, login, out, axe, dialogs };
    const operator = await takeViews(browser, options, 'operator', pages);
    await demo.makeAdmin();
    const admin = await takeViews(browser, options, 'admin', pages);
    const views = [...operator.views, ...admin.views];
    const failed = [...operator.failed, ...admin.failed];
    // A dialog neither account could open: its button has changed.
    const notOpened = dialogs
      .filter((d) => pages.some((p) => p.name === d.page) && !views.some((v) => v.page === d.page && v.opened === d.name))
      .map((d) => `${d.page}: ${d.name}`);
    writeFileSync(join(out, 'measurements.json'), JSON.stringify({ views, failed, notOpened }, null, 1) + '\n');
    console.error(`ui-review: ${views.length} views in ${Math.round((Date.now() - began) / 1000)} s`);
    for (const dialog of notOpened) console.error(`ui-review: no dialog opened for ${dialog}`);
    for (const f of failed) console.error(`ui-review: failed: ${f.page} ${f.role} ${f.theme} ${f.width}: ${f.message}`);
    console.error(`ui-review: the pictures and measurements.json are in ${out}`);
    if (failed.length > 0) process.exitCode = 1;
  } finally {
    await remove();
  }
}

const args = process.argv.slice(2);
try {
  const names = pageNames();
  if (args.length === 1 && args[0] === '--list') {
    console.log(names.join('\n'));
  } else {
    const unknown = args.find((name) => !names.includes(name));
    if (unknown !== undefined) {
      console.error(`ui-review: no page "${unknown}"; the pages are: ${names.join(' ')}`);
      process.exitCode = 2;
    } else {
      await review(args);
    }
  }
} catch (error) {
  console.error(`ui-review: ${error.message}`);
  process.exitCode = 1;
}
