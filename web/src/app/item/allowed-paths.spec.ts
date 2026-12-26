import { TestBed } from "@angular/core/testing";
import { Router } from "@angular/router";
import {
  Dispatcher,
  event,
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
import type { AllowedPaths, ReadEvent } from "../data/read";
import { allowPathsRefusals, allowPathsWithin } from "./allowed-paths";

const text = "a".repeat(64);
let dispatcher: Dispatcher;
let element: HTMLElement;
let session: FakeSession;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
  TestBed.tick();
}

async function render(): Promise<void> {
  const path = "/items/acme/shop/42";
  TestBed.configureTestingModule({
    providers: [
      appConfig.providers,
      { provide: Session, useValue: session },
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
  // The code of the page is loaded before the navigation ends.
  await TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
  await settle(1);
}

const paths = (more: Partial<AllowedPaths> = {}): AllowedPaths => ({
  version: 1,
  repo: "acme/shop",
  number: 42,
  may_change: true,
  body_sha256: text,
  allowed: false,
  never: [".github/workflows/", "docs/adr/"],
  merged: [],
  ...more,
});

const requests = (method: string) =>
  dispatcher.requests.filter(
    (r) =>
      r.url.pathname === "/v1/allowed-paths" &&
      (r.init.method ?? "GET") === method,
  );
const button = (label: string, within: ParentNode = element) =>
  [...within.querySelectorAll("button")].find(
    (b) => b.textContent!.trim() === label,
  );
const offer = () => button("Allow all protected paths");
const back = () => button("Take the permission back");
const dialog = () => document.querySelector<HTMLElement>('[role="dialog"]');
const shown = (of: Element = element.querySelector("app-allowed-paths")!) =>
  of.textContent!.replace(/\s+/g, " ").trim();
const answer = () =>
  element.querySelector('app-allowed-paths [role="status"]')!;

const past = (...events: ReadEvent[]) => ({
  0: Dispatcher.answer({
    version: 1,
    repo: "acme/shop",
    number: 42,
    events,
    position: 16,
    more: false,
  }),
});

async function allow(): Promise<void> {
  offer()!.click();
  await settle(1);
  button("Allow", dialog()!)!.click();
  await settle(1);
}

describe("the permission for protected paths on the page of an item", () => {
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
    session = new FakeSession();
    dispatcher.me = { user: "alice", roles: ["admin"] };
    dispatcher.snapshot = state(16, { items: [item(42)] });
    dispatcher.itemParts = past(event(3, "item.accepted"));
    dispatcher.allowed = paths();
  });

  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it("is offered to who may give it, and shows nothing to others without one", async () => {
    await render();
    expect(offer()).toBeDefined();
    expect(requests("GET")[0].url.search).toBe("?repo=acme%2Fshop&number=42");
  });

  it.each([
    ["who may not", paths({ may_change: false })],
    ["a dispatcher that does not know it", undefined],
  ])("shows nothing to %s", async (_, answered) => {
    dispatcher.allowed = answered;
    await render();

    expect(offer()).toBeUndefined();
    expect(shown()).toBe("");
  });

  it("says to everybody who allowed it and when", async () => {
    dispatcher.allowed = paths({
      may_change: false,
      allowed: true,
      by: "owner",
      since: "2026-12-22T10:00:00Z",
    });
    await render();

    expect(shown()).toContain("All protected paths are allowed by owner");
    expect(
      element.querySelector(
        "app-allowed-paths time, app-allowed-paths app-ago",
      ),
    ).not.toBeNull();
    expect(back()).toBeUndefined();
  });

  it("explains it first, with the focus on Cancel, which sends nothing", async () => {
    await render();
    offer()!.click();
    await settle(1);

    const says = shown(dialog()!);
    expect(says).toContain("Allow acme/shop #42 all protected paths?");
    expect(says).toContain("The review and the checks stay as they are.");
    expect(says).toContain("These stay with a person:");
    expect(
      [...dialog()!.querySelectorAll("li")].map((li) => li.textContent),
    ).toEqual([".github/workflows/", "docs/adr/"]);
    expect(says).toContain("ends when that changes");
    expect(says).not.toContain("waits only for this");
    expect(document.activeElement!.textContent!.trim()).toBe("Cancel");
    button("Cancel", dialog()!)!.click();
    await settle(1);
    expect(dialog()).toBeNull();
    expect(requests("POST")).toHaveLength(0);
  });

  it("says that an item handed over for a protected path is merged", async () => {
    dispatcher.snapshot = state(16, {
      items: [{ ...item(42, "handover"), handover_code: "protected_path" }],
    });
    await render();
    offer()!.click();
    await settle(1);

    expect(shown(dialog()!)).toContain("merged now, without another review");
  });

  it("allows the text that was seen, once, and takes it back", async () => {
    await render();
    await allow();

    expect(
      requests("POST").map((r) => JSON.parse(String(r.init.body))),
    ).toEqual([
      { repo: "acme/shop", number: 42, allow: true, body_sha256: text },
    ]);
    expect(answer().textContent).toBe("All protected paths are allowed.");
    expect(document.activeElement).toBe(answer());
    expect(shown()).toContain("allowed by alice");

    back()!.click();
    await settle(1);
    expect(JSON.parse(String(requests("POST")[1].init.body))).toEqual({
      repo: "acme/shop",
      number: 42,
      allow: false,
    });
    expect(answer().textContent).toBe("The permission was taken back.");
    expect(offer()).toBeDefined();
  });

  it("reads it again after an event that may change it", async () => {
    await render();
    const before = requests("GET").length;
    dispatcher.allowed = paths({
      allowed: true,
      by: "owner",
      since: "2026-12-22T10:59:00Z",
    });
    dispatcher.stream.send(event(17, "item.paths_allowed", { by: "owner" }));
    await settle(1000);

    expect(requests("GET").length).toBeGreaterThan(before);
    expect(shown()).toContain("allowed by owner");
  });

  it("names the paths a merge changed by it", async () => {
    dispatcher.allowed = paths({
      may_change: false,
      merged: ["go.mod", "internal/store/a.go"],
      merged_by: "owner",
    });
    await render();

    expect(shown()).toContain("Merged by the permission of owner");
    expect(
      [...element.querySelectorAll("app-allowed-paths li")].map(
        (li) => li.textContent,
      ),
    ).toEqual(["go.mod", "internal/store/a.go"]);
    expect(offer()).toBeUndefined();
  });

  it.each(Object.keys(allowPathsRefusals))(
    "says why it is refused: %s",
    async (code) => {
      dispatcher.allowances.push(
        Dispatcher.answer({ error: code }, code === "no_right" ? 403 : 409),
      );
      await render();
      await allow();

      expect(allowPathsRefusals[code]).toMatch(/^[A-Z].*\.$/);
      expect(answer().textContent).toBe(allowPathsRefusals[code]);
    },
  );

  it.each([
    [404, "There is no such item, or you may not see it."],
    [500, "The dispatcher failed, so it is not known"],
    [409, "The dispatcher refused the change (status 409)."],
  ])("says what another answer means: %i", async (status, says) => {
    dispatcher.allowances.push(
      Dispatcher.answer({ error: "moon_phase" }, status),
    );
    await render();
    await allow();

    expect(answer().textContent).toContain(says);
  });

  it("gives up a request without an answer, and sends nothing again", async () => {
    dispatcher.allowances.push(new Promise<Response>(() => undefined));
    await render();
    await allow();
    await settle(allowPathsWithin);

    expect(requests("POST")).toHaveLength(1);
    expect(requests("POST")[0].init.signal!.aborted).toBe(true);
    expect(answer().textContent).toContain(
      "No answer came, so it is not known",
    );
  });
});
