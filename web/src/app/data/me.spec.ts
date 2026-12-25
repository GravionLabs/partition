import { TestBed } from '@angular/core/testing';
import { Dispatcher, FakeSession, origin } from '../../testing/dispatcher';
import { BROWSER } from '../auth/browser';
import { Session } from '../auth/session';
import { FETCH } from './api';
import { Me } from './me';

describe('Me', () => {
  let dispatcher: Dispatcher;
  let me: Me;
  let answers: (Response | Promise<Response>)[];
  const reads = () => dispatcher.requests.filter((r) => r.url.pathname === '/v1/me').length;

  beforeEach(() => {
    dispatcher = new Dispatcher();
    answers = [];
    const fetch: typeof globalThis.fetch = async (input, init) => {
      const usual = await dispatcher.fetch(input, init);
      return answers.shift() ?? usual;
    };
    TestBed.configureTestingModule({
      providers: [
        { provide: Session, useValue: new FakeSession() },
        { provide: FETCH, useValue: fetch },
        { provide: BROWSER, useValue: { href: () => `${origin}/`, assign: () => undefined } },
      ],
    });
    me = TestBed.inject(Me);
  });

  it.each([
    // roles, then operates and changes for one's own and another's
    [[], false, false, false, false],
    [['operator'], true, false, true, false],
    [['admin'], false, false, true, true],
    [['operator', 'admin'], true, true, true, true],
  ])('with the roles %j', async (roles, own, other, changesOwn, changesOther) => {
    dispatcher.me = { user: 'alice', roles };
    await me.read();

    expect([me.operates('alice'), me.operates('bob')]).toEqual([own, other]);
    expect([me.changes('alice'), me.changes('bob')]).toEqual([changesOwn, changesOther]);
  });

  it('may do nothing before it is read', () => {
    expect([me.operates(undefined), me.changes(undefined)]).toEqual([false, false]);
  });

  it('reads once, also when asked twice at a time', async () => {
    await Promise.all([me.read(), me.read()]);
    await me.read();

    expect(reads()).toBe(1);
    expect(me.me()?.user).toBe('alice');
  });

  it('tries a failed read again', async () => {
    answers.push(Dispatcher.answer({}, 500));
    await me.read();
    expect(me.me()).toBeNull();

    await me.read();

    expect(me.me()?.user).toBe('alice');
  });

  it('keeps what it knows until the answer after outdate, and drops it on forget', async () => {
    await me.read();
    dispatcher.me = { user: 'alice', roles: ['admin'] };

    me.outdate();
    expect(me.operates('alice')).toBe(true);
    await me.read();
    expect(me.changes('bob')).toBe(true);

    me.forget();
    expect(me.me()).toBeNull();
    await me.read();
    expect(reads()).toBe(3);
  });

  it('does not take an answer that was asked for before forget', async () => {
    let answer!: (response: Response) => void;
    answers.push(new Promise((done) => (answer = done)));
    const before = me.read();

    me.forget();
    answer(Dispatcher.answer({ user: 'alice', roles: ['admin'] }));
    await before;
    expect(me.me()).toBeNull();

    await me.read();
    expect(me.operates('alice')).toBe(true);
  });
});
