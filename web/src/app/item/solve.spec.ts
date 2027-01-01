import { TestBed } from "@angular/core/testing";
import { Router } from "@angular/router";
import {
  Dispatcher,
  FakeSession,
  item,
  origin,
  state,
} from "../../testing/dispatcher";
import { App } from "../app";
import { appConfig } from "../app.config";
import { BROWSER } from "../auth/browser";
import { Session } from "../auth/session";
import { FETCH } from "../data/api";
import { Follower } from "../data/follower";
import { maySolve } from "./solve";

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(path: string): Promise<void> {
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: new FakeSession() },
      { provide: FETCH, useValue: dispatcher.fetch },
      {
        provide: BROWSER,
        useValue: { href: () => origin + path, assign: () => undefined },
      },
    ],
  });
  const fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  // Focus needs the element in the page.
  document.body.append(element);
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
}

const button = (text: string, within: ParentNode = element) =>
  [...within.querySelectorAll("button")].find(
    (b) => b.textContent!.trim() === text,
  );
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');

async function start(path: string, can = true): Promise<void> {
  dispatcher.snapshot = state(16, {
    items: [
      {
        ...item(42, "handover"),
        title: "Add a basket",
        handover_reason: "checks red",
        can_give_back: true,
        can_solve: can,
      },
    ],
  });
  dispatcher.itemParts = {
    "0": Response.json({ version: 1, events: [], next: 0, more: false }),
  };
  await render(path);
}

describe.each([
  ["the page of an item", "/items/acme/shop/42"],
  ['the row of "Needs you"', "/"],
  ["the board", "/board"],
])("Try to solve on %s", (_, path) => {
  beforeEach(() => {
    vi.useFakeTimers({ now: Date.parse("2026-12-22T11:00:00Z") });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    // jsdom has no layout, so the focus trap of the dialog would find nothing to focus.
    vi.spyOn(HTMLElement.prototype, "getClientRects").mockReturnValue([
      {},
    ] as never);
    dispatcher = new Dispatcher();
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  const sent = () =>
    dispatcher.requests.filter((r) => r.url.pathname === "/v1/solve");

  it.each([
    [
      "with the note",
      "the invoice is open",
      { repo: "acme/shop", number: 42, note: "the invoice is open" },
    ],
    ["without a note", "", { repo: "acme/shop", number: 42 }],
  ])("sends the request %s", async (_, note, body) => {
    await start(path);

    button("Try to solve")!.click();
    await settle(1);
    const text = dialog()!.querySelector("textarea")!;
    text.value = note;
    text.dispatchEvent(new Event("input"));
    button("Try to solve", dialog()!)!.click();
    await settle(1);

    expect(sent().map((r) => JSON.parse(String(r.init.body)))).toEqual([body]);
  });

  it("is not offered where the flow cannot solve", async () => {
    await start(path, false);

    expect(button("Try to solve")).toBeUndefined();
  });

  it("is not offered to who may not give the item back", async () => {
    dispatcher.me = { user: "alice", roles: [] };
    await start(path);

    expect(button("Try to solve")).toBeUndefined();
  });
});

it("may be asked for a handed-over item, not for one that waits", () => {
  const me = { operates: () => true } as unknown as Parameters<
    typeof maySolve
  >[1];
  const can = { can_give_back: true, can_solve: true };

  expect(maySolve({ ...item(42, "handover"), ...can }, me)).toBe(true);
  expect(maySolve({ ...item(42, "wait"), ...can }, me)).toBe(false);
});
