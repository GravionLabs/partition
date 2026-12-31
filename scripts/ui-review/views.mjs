// Takes and measures the views of the pages in a signed-in browser.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

export const THEMES = ['light', 'dark'];
export const WIDTHS = [1440, 400];
const HEIGHT = 900;
// The dispatcher refuses more than 8 event streams of one account.
const PAGES_AT_ONCE = 6;
const WAIT = 60_000;

const measure = readFileSync(new URL('./measure.js', import.meta.url), 'utf8');

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// Asks the page in a loop until the script is true: a wait of Playwright hangs
// on the redirect of the sign-in.
async function until(page, what, script) {
  const end = Date.now() + WAIT;
  for (;;) {
    let value;
    try {
      value = await page.evaluate(script);
    } catch {
      // The page is being replaced.
    }
    if (value === true) return;
    if (typeof value === 'string' && value.startsWith('error: ')) throw new Error(`${what}: the page shows ${value.slice(7)}`);
    if (Date.now() > end) throw new Error(`${what}: not after ${WAIT / 1000} s`);
    await sleep(50);
  }
}

const ready = (setup, data) => `(() => { const state = ${setup.pageState.replace('%s', () => data)}; return state === 'ready' || state; })()`;

// Signs the tab in. Nothing of the password is in an error: it is an argument of
// the script and no part of it.
async function signIn(page, setup, login) {
  await page.goto(login.address + '/');
  const end = Date.now() + WAIT;
  for (;;) {
    try {
      const done = await page.evaluate(
        ({ user, password, origin }) => {
          const form = document.querySelector('#username');
          if (form && location.origin === origin) {
            if (form.dataset.sent) return false;
            form.dataset.sent = 'true';
            form.value = user;
            document.querySelector('#password').value = password;
            document.querySelector('#kc-login').click();
            return false;
          }
          const button = [...document.querySelectorAll('button')].find((n) => n.textContent.trim() === 'Sign in');
          if (button && !button.dataset.sent) {
            button.dataset.sent = 'true';
            button.click();
          }
          return document.querySelector('app-rows') !== null;
        },
        { ...login, origin: login.address },
      );
      if (done) break;
    } catch {
      // The page is being replaced.
    }
    if (Date.now() > end) throw new Error(`the sign-in: not after ${WAIT / 1000} s`);
    await sleep(50);
  }
  await until(page, 'the sign-in', ready(setup, setup.signedIn));
}

// Opens a dialog of the page; false when the page has no button for it, as for
// a person without the right.
async function open(page, dialog) {
  if (dialog.key) {
    await page.keyboard.press(dialog.key);
  }
  for (const click of dialog.clicks ?? []) {
    const target = page
      .getByRole(click.role ?? 'button', { name: click.name })
      .filter({ visible: true })
      .first();
    // A button may come with the data of its page.
    const there = await target.waitFor({ timeout: 3000 }).then(() => true, () => false);
    if (!there || (await target.isDisabled())) return false;
    await target.click();
    await until(page, `the dialog ${dialog.name}`, 'window.__pending === 0');
  }
  await until(page, `the dialog ${dialog.name}`, `[...document.querySelectorAll('[role="dialog"], [role="alertdialog"]')]
    .some((n) => n.getBoundingClientRect().height > 1) && window.__pending === 0`);
  return true;
}

async function takeView(page, { setup, address, out, axe }, view, dialog) {
  const { theme, width, role } = view;
  await page.emulateMedia({ colorScheme: theme });
  await page.setViewportSize({ width, height: HEIGHT });
  await page.goto(address + view.page.path);
  const data = `document.documentElement.classList.contains('app-dark') === ${theme === 'dark'} && ${view.page.data}`;
  await until(page, view.page.name, ready(setup, data));
  if (dialog?.path) {
    await page.goto(address + dialog.path);
    await until(page, dialog.path, ready(setup, `document.documentElement.classList.contains('app-dark') === ${theme === 'dark'}`));
  }
  if (dialog && !(await open(page, dialog))) return null;
  // A dialog may have left what the data of the page names.
  const loaded = dialog ? 'window.__pending === 0' : ready(setup, data);
  const full = await page.evaluate(setup.fullHeight);
  if (full > HEIGHT) {
    await page.setViewportSize({ width, height: Math.ceil(full) });
    await until(page, view.page.name, loaded);
  }
  const name = [view.page.name, dialog?.name, role, theme, width].filter(Boolean).join('-');
  const picture = `${name}.png`;
  await page.screenshot({ path: join(out, picture), animations: 'disabled' });
  const measured = await page.evaluate(measure);
  // DevTools runs the script, so the content security policy does not apply.
  if (!(await page.evaluate(`typeof window.axe === 'object'`))) await page.evaluate(axe + '\n;true');
  measured.axe = await page.evaluate(async (inDialog) => {
    const context = inDialog ? { include: ['[role="dialog"], [role="alertdialog"]'] } : document;
    const result = await window.axe.run(context, { resultTypes: ['violations'] });
    return result.violations.map((v) => ({
      rule: v.id, impact: v.impact, help: v.help,
      targets: v.nodes.slice(0, 5).map((n) => n.target.join(' ')),
    }));
  }, measured.dialog !== undefined);
  return { page: view.page.name, opened: dialog?.name, role, theme, width, picture, ...measured };
}

// A tab with a context of its own, signed in. The proxy of the demo speaks
// HTTP/1.1, so the tabs of one context would share 6 connections, and their
// event streams would take them all.
async function newTab(browser, { setup, login }) {
  const context = await browser.newContext({
    ignoreHTTPSErrors: true, locale: setup.locale, timezoneId: setup.zone, viewport: { width: WIDTHS[0], height: HEIGHT },
  });
  await context.addInitScript({ content: setup.countRequests });
  await context.addInitScript({ content: setup.emptyInstance });
  const tab = await context.newPage();
  await signIn(tab, setup, login);
  // From here on: a page signs in by the clock of the machine.
  await tab.addInitScript({ content: setup.clock });
  return tab;
}

// Takes all views of one account, each with the dialogs of its page. Gives the
// measured views and those that failed.
export async function takeViews(browser, options, role, pages) {
  const { login, dialogs } = options;
  const queue = pages.flatMap((page) => THEMES.flatMap((theme) => WIDTHS.map((width) => ({ page, theme, width, role }))));
  const views = [];
  const failed = [];
  const tabs = [];
  // One after another, so that the sign-ins do not meet at Keycloak.
  for (let i = 0; i < Math.min(PAGES_AT_ONCE, queue.length); i++) {
    tabs.push(await newTab(browser, options));
  }
  await Promise.all(
    tabs.map(async (tab) => {
      for (let view = queue.shift(); view; view = queue.shift()) {
        for (const dialog of [undefined, ...dialogs.filter((d) => d.page === view.page.name && (role === 'admin' || !d.admin))]) {
          try {
            const taken = await takeView(tab, { ...options, address: login.address }, view, dialog);
            if (taken) views.push(taken);
          } catch (error) {
            // An address may hold a code of the sign-in.
            const message = error.message.split('\n')[0].replace(/\?\S*/g, '');
            failed.push({ page: view.page.name, opened: dialog?.name, role, theme: view.theme, width: view.width, message });
          }
        }
      }
    }),
  );
  await Promise.all(tabs.map((tab) => tab.context().close()));
  const key = (v) => [v.page, v.opened ?? '', v.theme, v.width].join(' ');
  views.sort((a, b) => key(a).localeCompare(key(b)));
  return { views, failed };
}
