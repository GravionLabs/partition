import { Docs } from '../data/docs';
import { HttpBackend } from '@angular/common/http';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { issuer, Provider } from '../../testing/provider';
import { BROWSER } from './browser';
import { returnKey, signInWithin } from './oidc-session';
import { Session } from './session';
import { provideSignIn } from './sign-in';

const origin = 'https://server.example:8444';

/** A tab of the browser: its address, and where the app sends it. */
class Tab {
  assigned: string[] = [];
  constructor(public address: string) {}
  href = () => this.address;
  assign = (url: string) => void this.assigned.push(url);
  get left(): URL {
    return new URL(this.assigned[this.assigned.length - 1]);
  }
}

/** A new load of the app in a tab, as after a redirect or a reload. */
function load(provider: Provider, tab: Tab): Session {
  TestBed.resetTestingModule();
  TestBed.configureTestingModule({
    providers: [
      provideRouter([{ path: '**', children: [] }]),
      provideSignIn(),
      { provide: HttpBackend, useValue: provider },
      { provide: BROWSER, useValue: tab },
    ],
  });
  return TestBed.inject(Session);
}

function stored(storage: Storage): string {
  return Array.from({ length: storage.length }, (_, i) => storage.getItem(storage.key(i)!)).join();
}

/** A visit, the answer of the provider, and the load that follows it. */
async function signIn(provider: Provider, path = '/') {
  const tab = new Tab(origin + path);
  expect(await load(provider, tab).start()).toBe('redirecting');
  await vi.waitFor(() => expect(tab.assigned).toHaveLength(1));
  const authorize = tab.left;
  tab.address = provider.accept(authorize);
  const session = load(provider, tab);
  const started = await session.start();
  return { tab, session, started, authorize };
}

describe('OidcSession', () => {
  let provider: Provider;

  beforeAll(async () => {
    // jsdom has no storage here.
    for (const name of ['sessionStorage', 'localStorage'] as const) {
      const items = new Map<string, string>();
      Object.defineProperty(window, name, {
        configurable: true,
        value: {
          getItem: (k: string) => items.get(k) ?? null,
          setItem: (k: string, v: string) => void items.set(k, String(v)),
          removeItem: (k: string) => void items.delete(k),
          clear: () => items.clear(),
          key: (i: number) => [...items.keys()][i] ?? null,
          get length() {
            return items.size;
          },
        },
      });
    }
  });

  beforeEach(async () => {
    window.sessionStorage.clear();
    window.localStorage.clear();
    provider = await Provider.create();
  });

  it('signs in with the code flow and PKCE', async () => {
    const { session, started, authorize } = await signIn(provider);

    expect(authorize.origin + authorize.pathname).toBe(`${issuer}/auth`);
    expect(authorize.searchParams.get('response_type')).toBe('code');
    expect(authorize.searchParams.get('redirect_uri')).toBe(`${origin}/`);
    expect(authorize.searchParams.get('code_challenge_method')).toBe('S256');
    expect(provider.grants[0].get('grant_type')).toBe('authorization_code');
    const verifier = provider.grants[0].get('code_verifier')!;
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(verifier));
    expect(authorize.searchParams.get('code_challenge')).toBe(
      btoa(String.fromCharCode(...new Uint8Array(digest)))
        .replaceAll('+', '-')
        .replaceAll('/', '_')
        .replace(/=+$/, ''),
    );
    expect(started).toBe('signedIn');
    expect(await session.token()).toBe('access-1');
    expect(session.name()).toBe('Alice Doe');
  });

  it('takes the address of the documentation from /config.json', async () => {
    provider.docsURL = 'https://docs.example/p';

    await signIn(provider);

    expect(TestBed.inject(Docs).url('worker')).toBe('https://docs.example/p/worker');
  });

  it('has no links into the documentation without the address', async () => {
    await signIn(provider);

    expect(TestBed.inject(Docs).url()).toBe('');
  });

  it('keeps no token in the storage of the browser', async () => {
    const { session } = await signIn(provider);
    expect(await session.renew()).toBe('renewed');

    const all = stored(window.sessionStorage) + stored(window.localStorage);
    for (const secret of ['access-', 'refresh-', 'eyJ']) {
      expect(all).not.toContain(secret);
    }
  });

  it('brings the person to the address they asked for', async () => {
    await signIn(provider, '/items?repo=a%2Fb#top');

    expect(TestBed.inject(Router).url).toBe('/items?repo=a%2Fb#top');
    expect(window.sessionStorage.getItem(returnKey)).toBeNull();
  });

  it('keeps that address when the person has to sign in with the form', async () => {
    const tab = new Tab(`${origin}/?item=7`);
    await load(provider, tab).start();
    await vi.waitFor(() => expect(tab.assigned).toHaveLength(1));
    const state = tab.left.searchParams.get('state')!;
    tab.address = `${origin}/?error=login_required&state=${state}`;
    const session = load(provider, tab);
    expect(await session.start()).toBe('signedOut');
    // The browser shows what the router navigated to.
    tab.address = origin + TestBed.inject(Router).url;
    session.signIn();
    await vi.waitFor(() => expect(tab.assigned).toHaveLength(2));
    tab.address = provider.accept(tab.left);
    await load(provider, tab).start();

    expect(TestBed.inject(Router).url).toBe('/?item=7');
  });

  it('never goes to another origin after the sign-in', async () => {
    const tab = new Tab(`${origin}/`);
    await load(provider, tab).start();
    await vi.waitFor(() => expect(tab.assigned).toHaveLength(1));
    window.sessionStorage.setItem(returnKey, '//evil.example/x');
    tab.address = provider.accept(tab.left);
    await load(provider, tab).start();

    expect(TestBed.inject(Router).url).toBe('/');
  });

  it('asks the provider for its session without a form on a new load', async () => {
    const { tab } = await signIn(provider);
    tab.address = `${origin}/`;

    expect(await load(provider, tab).start()).toBe('redirecting');
    await vi.waitFor(() => expect(tab.assigned).toHaveLength(2));
    expect(tab.left.searchParams.get('prompt')).toBe('none');
  });

  it('is signed out when the provider has no session, and then asks with its form', async () => {
    const tab = new Tab(`${origin}/?error=login_required&state=s`);
    const session = load(provider, tab);

    expect(await session.start()).toBe('signedOut');
    expect(tab.assigned).toHaveLength(0);
    tab.address = `${origin}/`;
    session.signIn();
    await vi.waitFor(() => expect(tab.assigned).toHaveLength(1));
    expect(tab.left.searchParams.has('prompt')).toBe(false);
  });

  it('renews the token with the refresh token', async () => {
    const { session } = await signIn(provider);

    expect(await session.renew()).toBe('renewed');
    expect(provider.grants[1].get('grant_type')).toBe('refresh_token');
    expect(provider.grants[1].get('refresh_token')).toBe('refresh-1');
    expect(await session.token()).toBe('access-2');
  });

  it('says that the session ended when the provider refuses the refresh token', async () => {
    const { session } = await signIn(provider);
    provider.over = true;

    expect(await session.renew()).toBe('ended');
    expect(await session.token()).toBeNull();
  });

  it('says that the provider cannot be reached', async () => {
    provider.away = true;

    expect(await load(provider, new Tab(`${origin}/`)).start()).toBe('unreachable');
  });

  it('says so when the person asks to sign in and the provider cannot be reached', async () => {
    const tab = new Tab(`${origin}/?error=login_required&state=s`);
    const session = load(provider, tab);
    expect(await session.start()).toBe('signedOut');
    provider.away = true;

    expect(await session.signIn()).toBe(false);
    expect(tab.assigned).toEqual([]);
    provider.away = false;

    expect(await session.signIn()).toBe(true);
    await vi.waitFor(() => expect(tab.assigned).toHaveLength(1));
  });

  it('finishes a sign-in once the provider answers again', async () => {
    const tab = new Tab(`${origin}/`);
    await load(provider, tab).start();
    await vi.waitFor(() => expect(tab.assigned).toHaveLength(1));
    tab.address = provider.accept(tab.left);
    provider.away = true;
    const session = load(provider, tab);
    expect(await session.start()).toBe('unreachable');
    provider.away = false;

    expect(await session.start()).toBe('signedIn');
  });

  describe('when a request gets no answer', () => {
    // The limit runs on an interval; everything else keeps its real time.
    beforeEach(() => void vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] }));
    afterEach(() => void vi.useRealTimers());

    /** Starts, and lets the limit pass once the request to `path` is out. */
    async function startInVain(session: Session, path: string) {
      const asked = provider.requests.length;
      provider.silent = path;
      let ended = false;
      const started = session.start().finally(() => (ended = true));
      await vi.waitFor(() =>
        expect(provider.requests.slice(asked).some((r) => r.endsWith(path))).toBe(true),
      );
      vi.advanceTimersByTime(signInWithin - 2_000);
      await new Promise((resolve) => setTimeout(resolve));
      expect(ended).toBe(false);
      vi.advanceTimersByTime(2_000);
      provider.silent = null;
      return started;
    }

    it('says that the provider cannot be reached', async () => {
      const session = load(provider, new Tab(`${origin}/`));

      expect(await startInVain(session, '/openid-configuration')).toBe('unreachable');
    });

    it('ends the exchange of the code, and finishes the sign-in with the next try', async () => {
      const tab = new Tab(`${origin}/items`);
      await load(provider, tab).start();
      await vi.waitFor(() => expect(tab.assigned).toHaveLength(1));
      tab.address = provider.accept(tab.left);
      const session = load(provider, tab);

      expect(await startInVain(session, '/token')).toBe('unreachable');
      expect(await session.start()).toBe('signedIn');
      expect(TestBed.inject(Router).url).toBe('/items');
    });
  });

  it('signs out at the provider', async () => {
    const { tab, session } = await signIn(provider);

    session.signOut();
    await vi.waitFor(() => expect(tab.assigned).toHaveLength(2));
    expect(tab.left.pathname).toBe('/realms/partition/logout');
    expect(tab.left.searchParams.get('post_logout_redirect_uri')).toBe(`${origin}/`);
    expect(await session.token()).toBeNull();
  });

  it('sends no access token to the provider', async () => {
    const { session } = await signIn(provider);
    await session.renew();

    expect(provider.authorizations).toEqual([]);
    expect(provider.requests.join()).not.toContain('access-');
  });
});
