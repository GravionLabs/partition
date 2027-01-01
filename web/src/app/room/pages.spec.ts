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
import { chosen, pick } from "../../testing/select";
import { App } from "../app";
import { appConfig } from "../app.config";
import { BROWSER } from "../auth/browser";
import { Session } from "../auth/session";
import { FETCH } from "../data/api";
import type { ReadFlows, ReadState } from "../data/read";
import { Follower } from "../data/follower";
import { narrowBelow } from "./board";

let dispatcher: Dispatcher;
let element: HTMLElement;

// The route loads the page of the workers when it is opened, which no fake time waits for.
beforeAll(async () => {
  await import("./workers-page");
});

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(snapshot: ReadState, path: string): Promise<void> {
  dispatcher.snapshot = snapshot;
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
  const navigated = TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
  // A page is loaded on its first visit, which may take longer than that.
  await navigated;
  await settle();
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, " ").trim();
/** The cells of the board, without a grouping one per column. */
const cell = (column: number) =>
  element.querySelectorAll("app-board .board .cell")[column];
/** A card without its tag, and the tag. */
const cardText = (card: Element) => {
  const tag = clean(card.querySelector("hx-tag.state")!);
  return `${tag}: ${clean(card).replace(`${tag} `, "")}`;
};
const columns = () =>
  [...element.querySelectorAll("app-board h2.step")].map((heading, at) => ({
    heading: clean(heading),
    cards: [...cell(at).querySelectorAll("a[data-key]:not([target])")].map(
      cardText,
    ),
  }));
function expectGitHubLink(within: Element, repo: string, number: number): void {
  const github = within.querySelector<HTMLAnchorElement>(
    `a[href="https://github.com/${repo}/issues/${number}"]`,
  )!;
  expect(github.target).toBe("_blank");
  expect(github.rel).toBe("noopener noreferrer");
  expect(github.getAttribute("aria-label")).toBe(
    `${repo} #${number} on GitHub (opens in a new tab)`,
  );
}
const link = (label: string) =>
  [...element.querySelectorAll<HTMLAnchorElement>("hx-nav-rail a")].find((a) =>
    (a.textContent + (a.getAttribute("title") ?? "")).includes(label),
  )!;

const at = (seconds: number) =>
  new Date(Date.parse("2026-12-22T10:00:00Z") - seconds * 1000).toISOString();

const worker = (name: string) => ({
  user: "alice",
  name,
  tags: ["linux"],
  slots: 2,
  used: 2,
  free: 0,
  last_seen: at(5),
  accounts_at_limit: [] as {
    harness: string;
    account: string;
    resets_at?: string;
  }[],
});

const lease = (number: number, repo = "acme/shop") => ({
  job: `job-${number}`,
  lease: `lease-${number}`,
  repo,
  number,
  user: "alice",
  worker: "mac",
  role: "review",
  since: at(240),
  expires_at: at(-600),
});

const full = () =>
  state(10, {
    workers: [worker("mac"), worker("server")],
    items: [
      { ...item(1, "handover"), title: "Stuck" },
      { ...item(2, "merge"), title: "Merging" },
      { ...item(3, "moon_phase"), title: "Unknown <b>step</b>" },
      { ...item(4, "implement"), title: "Builds" },
      { ...item(5, "review"), title: "Read", repo: "acme/app" },
      { ...item(6, "merged"), title: "Done" },
      { ...item(7, "merged"), repo: "acme/app" },
    ],
    leases: [lease(2), lease(5, "acme/app")],
  });

beforeEach(() => {
  vi.useFakeTimers({ now: Date.parse("2026-12-22T10:00:00Z") });
  window.matchMedia = (query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }) as unknown as MediaQueryList;
  dispatcher = new Dispatcher();
});

afterEach(() => {
  TestBed.inject(Follower).stop();
  element.remove();
  vi.useRealTimers();
});

describe("Board", () => {
  it("has a column per step that occurs, in the order of the flow, handover last", async () => {
    await render(full(), "/board");

    expect(columns().map((c) => c.heading)).toEqual([
      "implement 1 waiting",
      "review 1 running",
      "merge 1 running",
      "moon_phase 1 waiting",
      "handover 1 needs you",
    ]);
    // A column per step and no lanes.
    expect(element.querySelector("app-board .lane")).toBeNull();
    expect(element.querySelector("app-board")!.textContent).toContain(
      "Merged items: 2",
    );
    expect(element.querySelector("app-board")!.textContent).not.toContain(
      "Done",
    );
  });

  it("counts an item whose issue is closed, and gives it no card", async () => {
    const items = [
      item(1, "handover"),
      { ...item(2, "handover"), inactive: "withdrawn" },
      item(3, "closed"),
    ];
    await render(state(1, { items }), "/board");

    expect(columns()).toEqual([
      {
        heading: "handover 1 needs you",
        cards: ["Needs you: #1 No title No reason was recorded."],
      },
    ]);
    expect(clean(element.querySelector("app-board")!)).toContain(
      "Closed or taken back: 2",
    );
  });

  it("gives a step it does not know a column under its name", async () => {
    await render(
      state(1, { items: [{ ...item(3, "moon_phase"), title: "T <b>x</b>" }] }),
      "/board",
    );

    expect(columns()).toEqual([
      {
        heading: "moon_phase 1 waiting",
        cards: ["Waiting: #3 T <b>x</b> Waits in the step moon_phase."],
      },
    ]);
    expect(element.querySelector("app-board b")).toBeNull();
  });

  it("opens the item from its card, which can be focused", async () => {
    await render(full(), "/board");
    const card = element.querySelector<HTMLAnchorElement>(
      'a[data-key="acme/shop#4"]',
    )!;

    card.focus();
    expect(document.activeElement).toBe(card);
    expect(card.getAttribute("href")).toBe("/items/acme/shop/4");
    expect(card.target).toBe("");

    // The card moves to another column: the focus goes with it.
    dispatcher.stream.send(event(11, "item.step_changed", { to: "review" }, 4));
    await settle();
    expect(columns()[0].heading).toBe("review 1 running, 1 waiting");
    expect((document.activeElement as HTMLElement).dataset["key"]).toBe(
      "acme/shop#4",
    );
  });

  it("links a card to GitHub apart, named and announced as a new tab", async () => {
    await render(full(), "/board");

    expectGitHubLink(cell(0), "acme/shop", 4);
  });

  it("opens the page of the item on a click, and keeps the filter", async () => {
    await render(full(), "/board?repo=acme%2Fapp");

    element
      .querySelector<HTMLAnchorElement>('a[data-key="acme/app#5"]')!
      .click();
    // The code of the page of an item is loaded first.
    await vi.dynamicImportSettled();
    await settle(1);
    expect(TestBed.inject(Router).url).toBe(
      "/items/acme/app/5?repo=acme%2Fapp",
    );
  });

  it("keeps the focus on the GitHub link of a card that moves", async () => {
    await render(full(), "/board");
    const github = () =>
      element.querySelector<HTMLAnchorElement>(
        'app-board a[data-key="acme/shop#4 github"]',
      )!;
    github().focus();

    dispatcher.stream.send(event(11, "item.step_changed", { to: "review" }, 4));
    await settle();
    expect(document.activeElement).toBe(github());
  });

  it("names the worker of a running card, and why a waiting one waits", async () => {
    const waiting = {
      job: "job-4",
      repo: "acme/shop",
      number: 4,
      user: "alice",
      role: "implement",
      since: at(120),
      reason: "no_free_slot",
    };
    const items = [
      item(2, "review"),
      item(4),
      item(6, "fix"),
      item(7, "merge"),
    ];
    await render(
      state(1, { items, leases: [lease(2)], waiting_jobs: [waiting] }),
      "/board",
    );

    expect(columns().flatMap((c) => c.cards)).toEqual([
      expect.stringContaining(
        "Waiting: #4 No title No suitable worker has a free slot. Queued 2 min ago",
      ),
      expect.stringContaining(
        "Running: #2 No title review on mac Started 4 min ago",
      ),
      "Waiting: #6 No title Waits for its next session.",
      "Waiting: #7 No title Waits for the merge.",
    ]);
  });

  it("has one tag above the title of each card, with the priority beside it", async () => {
    const items = [{ ...item(1, "fix"), priority: "high" as const }];
    await render(state(1, { items }), "/board");

    const card = element.querySelector('app-board a[data-key="acme/shop#1"]')!;
    expect(card.querySelectorAll("hx-tag.state")).toHaveLength(1);
    const tags = card.querySelector(".tags")!;
    expect(clean(tags)).toBe("Waiting High priority");
    expect(tags.compareDocumentPosition(card.querySelector(".title")!)).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING,
    );
    expect(
      tags.querySelector("hx-tag.state .hx-tag-icon")!.className,
    ).toContain("pi pi-clock");
  });

  it("keeps the focus on a card that changes its state", async () => {
    await render(full(), "/board");
    const list = (name: string) =>
      element.querySelector(`app-board hx-list[aria-label="${name}"]`)!;
    list("review").querySelector("a")!.focus();

    dispatcher.snapshot = { ...full(), position: 11, leases: [lease(2)] };
    dispatcher.stream.send(event(11, "item.step_changed", { to: "review" }, 5));
    await settle(1000);

    const card = list("review").querySelector("a")!;
    expect(clean(card.querySelector("hx-tag.state")!)).toBe("Waiting");
    expect(document.activeElement).toBe(card);
  });

  it("builds its lists and cards from the components of the library", async () => {
    await render(state(1, { items: [item(1, "fix")] }), "/board");

    const cards = [...element.querySelectorAll("app-board hx-card.cell")];
    expect(cards).toHaveLength(1);
    expect(
      cards[0].querySelector("hx-list li > a.hx-list-row[data-key]"),
    ).not.toBeNull();

    // The link to GitHub is the action of its row: ArrowRight reaches it, Tab does not.
    const row = cards[0].querySelector<HTMLAnchorElement>("a.hx-list-row")!;
    const github = cards[0].querySelector<HTMLAnchorElement>(
      "a.hx-list-row-action",
    )!;
    expect(github.tabIndex).toBe(-1);
    row.focus();
    row.dispatchEvent(
      new KeyboardEvent("keydown", {
        key: "ArrowRight",
        keyCode: 39,
        bubbles: true,
      }),
    );
    expect(document.activeElement).toBe(github);
  });

  it("says that there is no open item", async () => {
    await render(state(1, { items: [item(1, "merged")] }), "/board");

    expect(clean(element.querySelector("app-board hx-empty-state")!)).toBe(
      "No open item.",
    );
    expect(element.querySelector("app-board")!.textContent).toContain(
      "Merged items: 1",
    );
  });
});

/** The answer of GET /v1/flows with one version of each named flow; `!` marks a person step. */
const flows = (named: Record<string, string[]>): ReadFlows => ({
  version: 1,
  flows: Object.entries(named).map(([name, steps]) => ({
    name,
    latest: 1,
    versions: [
      {
        version: 1,
        steps: steps.map((step) => ({
          name: step.replace("!", ""),
          kind: step.endsWith("!") ? ("person" as const) : ("session" as const),
        })),
        transitions: [],
      },
    ],
  })),
  routes: [],
});

const headings = () =>
  [...element.querySelectorAll("app-board h2.step")].map(clean);
const items = (...steps: string[]) => steps.map((step, i) => item(i + 1, step));
const stepNames = () => headings().map((h) => h.split(" ")[0]);

describe("Board, the order of the columns", () => {
  it("is that of the flow, a step of a new flow in its place and persons last", async () => {
    dispatcher.flows = flows({
      novel: [
        "new",
        "implement",
        "polish",
        "approval!",
        "checks",
        "repair",
        "merge",
        "handover!",
      ],
    });
    const novel = { name: "novel", version: 1 };
    const found = items(
      "handover",
      "approval",
      "merge",
      "repair",
      "checks",
      "polish",
      "implement",
    );
    await render(
      state(1, { items: found.map((i) => ({ ...i, flow: novel })) }),
      "/board",
    );

    expect(stepNames()).toEqual([
      "implement",
      "polish",
      "checks",
      "repair",
      "merge",
      "approval",
      "handover",
    ]);
    expect(headings()[0]).toBe("implement 1 waiting");
  });

  it("gives a step no flow names a column, before those for a person", async () => {
    dispatcher.flows = flows({ default: ["implement", "merge", "handover!"] });
    await render(
      state(1, { items: items("handover", "moon_phase", "merge") }),
      "/board",
    );

    expect(stepNames()).toEqual(["merge", "moon_phase", "handover"]);
  });

  it("is the order of today without an answer, with every item", async () => {
    await render(
      state(1, {
        items: items("handover", "moon_phase", "repair", "review", "implement"),
      }),
      "/board",
    );

    expect(
      dispatcher.requests.some((r) => r.url.pathname === "/v1/flows"),
    ).toBe(true);
    expect(stepNames()).toEqual([
      "implement",
      "review",
      "repair",
      "moon_phase",
      "handover",
    ]);
    expect(element.querySelectorAll("app-board li").length).toBe(5);
  });

  it("reads the flows again when an item follows another version", async () => {
    dispatcher.flows = flows({ default: ["implement", "merge"] });
    await render(state(1, { items: items("merge", "implement") }), "/board");
    expect(stepNames()).toEqual(["implement", "merge"]);

    dispatcher.flows = flows({
      default: ["implement", "merge"],
      other: ["polish"],
    });
    const added = { ...item(3, "polish"), flow: { name: "other", version: 1 } };
    dispatcher.snapshot = state(11, {
      items: [...items("merge", "implement"), added],
    });
    dispatcher.stream.send(event(11, "item.accepted", {}, 3));
    await settle(1000);

    expect(
      dispatcher.requests.filter((r) => r.url.pathname === "/v1/flows").length,
    ).toBe(2);
    expect(stepNames()).toEqual(["implement", "merge", "polish"]);
  });
});

describe("Board, grouped", () => {
  const mixed = () => {
    const s = full();
    s.items = s.items.map((i) => (i.number === 4 ? { ...i, user: "bob" } : i));
    return s;
  };
  const groups = () =>
    [...element.querySelectorAll("app-board .lane-name h2")].map(clean);
  const choose = (label: string) => pick("group", label, settle);

  it("has a heading per repository, and keeps the choice in the address", async () => {
    await render(mixed(), "/board");
    expect(groups()).toEqual([]);
    expect(chosen("group")).toBe("None");

    await choose("Repository");
    expect(TestBed.inject(Router).url).toBe("/board?group=repo");
    expect(groups()).toEqual(["acme/app 1", "acme/shop 4"]);
    expect(element.querySelector("app-board .repo")).toBeNull();
    expect(
      element.querySelector('app-board hx-list[aria-label="review, acme/app"]'),
    ).not.toBeNull();

    await choose("None");
    expect(TestBed.inject(Router).url).toBe("/board");
    expect(groups()).toEqual([]);
  });

  it("has a heading per user, from the address, and shows every card once", async () => {
    await render(mixed(), "/board?group=user");

    expect(groups()).toEqual(["alice 4", "bob 1"]);
    expect(chosen("group")).toBe("User");
    expect(element.querySelectorAll("app-board li").length).toBe(5);
    expect(reachable()).toBe(5);
    expect(element.querySelector("app-board")!.textContent).toContain(
      "Started",
    );
    // The headers and the tags are those of the board without a grouping.
    expect(headings()).toContain("handover 1 needs you");
    expect(element.querySelectorAll("app-board hx-tag.state")).toHaveLength(5);
  });

  it("leaves the cell of a group without a card empty", async () => {
    await render(mixed(), "/board?group=user");

    const empty = element.querySelector("app-board .lane .cell.empty")!;
    expect(empty.children.length).toBe(0);
  });

  it("ignores a word it does not know", async () => {
    await render(mixed(), "/board?group=moon");

    expect(groups()).toEqual([]);
    expect(chosen("group")).toBe("None");
  });

  it("keeps the focus on a card that changes its column", async () => {
    await render(mixed(), "/board?group=user");
    expect(groups()).toEqual(["alice 4", "bob 1"]);
    element
      .querySelector<HTMLAnchorElement>('app-board a[data-key="acme/shop#4"]')!
      .focus();

    dispatcher.stream.send(event(11, "item.step_changed", { to: "review" }, 4));
    await settle();
    expect((document.activeElement as HTMLElement).dataset["key"]).toBe(
      "acme/shop#4",
    );
  });
});

/** Every card is a link in the order of the keyboard, the card itself before its link to GitHub. */
const reachable = () =>
  [...element.querySelectorAll<HTMLAnchorElement>("app-board li > a")].filter(
    (a) =>
      a.hasAttribute("href") &&
      a.tabIndex === 0 &&
      !a.closest("[hidden], [inert]"),
  ).length;

describe("Board, narrow", () => {
  let resize: (narrow: boolean) => Promise<void>;

  beforeEach(() => {
    const media = {
      matches: true,
      listeners: new Set<() => void>(),
      addEventListener: (_: string, listener: () => void) =>
        media.listeners.add(listener),
      removeEventListener: (_: string, listener: () => void) =>
        media.listeners.delete(listener),
    };
    const other = window.matchMedia;
    window.matchMedia = (query: string) =>
      query === narrowBelow
        ? (media as unknown as MediaQueryList)
        : other(query);
    resize = async (narrow) => {
      media.matches = narrow;
      media.listeners.forEach((listener) => listener());
      await settle();
    };
  });

  const lists = () =>
    [...element.querySelectorAll("app-board hx-list")].map((list) =>
      list.getAttribute("aria-label"),
    );

  it("is one list per step, the running cards first", async () => {
    const s = full();
    s.items = [item(1, "review"), item(2, "review"), item(3, "implement")];
    s.leases = [lease(2)];
    await render(s, "/board");

    expect(element.querySelector("app-board .board")).toBeNull();
    expect(lists()).toEqual(["implement", "review"]);
    expect(headings()).toEqual([
      "implement 1 waiting",
      "review 1 running, 1 waiting",
    ]);
    const review = element.querySelector(
      'app-board hx-list[aria-label="review"]',
    )!;
    expect([...review.querySelectorAll(".number")].map(clean)).toEqual([
      "#2",
      "#1",
    ]);
  });

  it("lists the steps of each group below its heading", async () => {
    await render(full(), "/board?group=repo");

    expect(
      [...element.querySelectorAll("app-board section.group-list > h2")].map(
        clean,
      ),
    ).toEqual(["acme/app", "acme/shop"]);
    expect(lists()[0]).toBe("review, acme/app");
    expect(element.querySelectorAll("app-board li").length).toBe(5);
    expect(reachable()).toBe(5);
  });

  it("keeps the focus on a card when the state and the width change", async () => {
    await render(full(), "/board");
    const focused = () =>
      (document.activeElement as HTMLElement).dataset["key"];
    element
      .querySelector<HTMLAnchorElement>('app-board a[data-key="acme/shop#4"]')!
      .focus();

    dispatcher.stream.send(event(11, "item.step_changed", { to: "review" }, 4));
    await settle();
    expect(focused()).toBe("acme/shop#4");

    await resize(false);
    expect(element.querySelector("app-board .board")).not.toBeNull();
    expect(focused()).toBe("acme/shop#4");
  });
});

describe("Workers page", () => {
  it("shows the empty state without a worker", async () => {
    await render(state(10, { workers: [] }), "/workers");

    expect(
      clean(element.querySelector("app-worker-cards hx-empty-state")!),
    ).toBe("No worker.");
  });

  const blocks = () =>
    [...element.querySelectorAll("app-workers-page li")].map(clean);

  it("shows slots with sessions, tags, heartbeat and accounts at a limit", async () => {
    const s = full();
    s.workers[1].accounts_at_limit = [
      { harness: "claude", account: "main", resets_at: at(-7200) },
    ];
    await render(s, "/workers");

    expect(element.querySelectorAll("app-workers-page .slots i").length).toBe(
      4,
    );
    const [mac, server] = blocks();
    expect(mac).toContain("2 of 2 slots in use");
    expect(mac).toContain("acme/shop#2 review");
    expect(mac).toContain("acme/app#5 review");
    expect(mac).toContain("Tags: linux");
    expect(mac).toContain("Last heartbeat");
    expect(server).toContain("2 slots used by work that is not listed");
    expect(server).toContain("claude account main, free again in 2 h");
  });

  it("links a session to the page of its item, and to GitHub apart", async () => {
    await render(full(), "/workers");
    const mac = element.querySelector("app-workers-page li")!;
    const session = mac.querySelector<HTMLAnchorElement>(
      'a[data-key="acme/shop#2"]',
    )!;

    expect(session.getAttribute("href")).toBe("/items/acme/shop/2");
    expect(session.target).toBe("");
    expectGitHubLink(mac, "acme/shop", 2);

    session.click();
    await settle();
    expect(TestBed.inject(Router).url).toBe("/items/acme/shop/2");
  });

  it("follows the repository filter, and counts what it hides", async () => {
    await render(full(), "/workers?repo=acme%2Fapp");

    const [mac, server] = blocks();
    expect(mac).toContain("#5 review");
    expect(mac).not.toContain("#2 review");
    expect(mac).toContain("1 slot used outside this filter");
    expect(server).toContain("2 slots used outside this filter");
  });
});

describe("Workers page: cards", () => {
  const cards = () => [...element.querySelectorAll("app-workers-page li")];
  const tags = () =>
    cards().map((c) => [...c.querySelectorAll("hx-tag")].map(clean));
  const account = { harness: "claude", account: "main", resets_at: at(-7200) };
  const of = (
    name: string,
    more: Partial<ReadState["workers"][number]> = {},
  ) => ({
    ...worker(name),
    used: 0,
    free: 2,
    ...more,
  });
  const task = (number: number, repo: string, on = "mac") => ({
    repo,
    number,
    kind: "project-review",
    user: "alice",
    step: "running",
    sessions_used: 1,
    flow: { name: "review", version: 1 },
    lease: { ...lease(number, repo), lease: `task-${number}`, worker: on },
  });

  it("gives each worker one health tag, the first that applies", async () => {
    const all = {
      accounts_at_limit: [account],
      version_differs: true,
      version: "v0.1.0",
    };
    await render(
      state(1, {
        workers: [
          of("a", { ...all, last_seen: at(600) }),
          of("b", all),
          of("c", { version_differs: true, version: "v0.1.0" }),
          of("d", { version: "v0.2.0" }),
        ],
        dispatcher_version: "v0.2.0",
      }),
      "/workers",
    );

    expect(tags()).toEqual([
      ["Silent"],
      ["At its limit"],
      ["Other version"],
      ["Live"],
    ]);
    expect(
      cards().map((c) => c.querySelector(".hx-tag-icon")!.className),
    ).toEqual([
      expect.stringContaining("pi-exclamation-triangle"),
      expect.stringContaining("pi-gauge"),
      expect.stringContaining("pi-sync"),
      expect.stringContaining("pi-circle-fill"),
    ]);
    // What the tag does not say is still there.
    for (const card of cards().slice(0, 2)) {
      expect(clean(card)).toContain(
        "At its limit: claude account main, free again in 2 h",
      );
      expect(clean(card)).toContain(
        "Version v0.1.0 · not that of the dispatcher, v0.2.0",
      );
    }
    expect(clean(cards()[3])).toContain(
      "Version v0.2.0 · the version of the dispatcher",
    );
  });

  it("shows used, free and held back slots, who set a limit and until when", async () => {
    const until = at(-7200);
    await render(
      state(1, {
        workers: [
          of("hand", {
            slots: 4,
            used: 1,
            free: 1,
            limit: 2,
            slots_by: "by_hand",
            slots_until: until,
          }),
          of("open", {
            slots: 4,
            used: 3,
            free: 0,
            limit: 1,
            slots_by: "by_hand",
          }),
          of("plan", {
            slots: 2,
            free: 1,
            limit: 1,
            slots_by: "schedule",
            slots_until: until,
          }),
          of("full", { slots_by: "maximum" }),
          of("next", { slots_by: "maximum", slots_until: until }),
        ],
      }),
      "/workers",
    );

    const [hand, open, plan, full, next] = cards().map(clean);
    const date = /until 12\/\d{2}\/2026/;
    expect(hand).toContain("1 of 4 slots in use · 1 free · 2 held back");
    expect(hand).toContain(
      "Limit: 2 slots, decided by a limit set by hand, until",
    );
    expect(hand).toMatch(date);
    expect(open).toContain("3 of 4 slots in use · 0 free · 1 held back");
    expect(open).toContain(
      "Limit: 1 slot, decided by a limit set by hand, until someone removes it.",
    );
    expect(plan).toContain("Limit: 1 slot, decided by the schedule, until");
    expect(plan).toMatch(date);
    expect(full).toContain("0 of 2 slots in use · 2 free · 0 held back");
    expect(full).not.toContain("Limit:");
    expect(full).not.toContain("Decided by");
    expect(next).toContain("Decided by the maximum, until");
    const bar = (i: number) =>
      [...cards()[i].querySelectorAll(".slots i")].map((s) => s.className);
    expect(bar(0)).toEqual(["used", "free", "held", "held"]);
    expect(bar(1)).toEqual(["used", "used", "used", "held"]);
  });

  it("shows the kept worktrees of a worker that has any, with their size", async () => {
    await render(
      state(1, {
        workers: [
          of("two", { kept_worktrees: 2, kept_bytes: 1_400_000_000 }),
          of("one", { kept_worktrees: 1, kept_bytes: 512 }),
          of("none", { kept_worktrees: 0, kept_bytes: 0 }),
          of("silent"),
        ],
      }),
      "/workers",
    );

    const [two, one, none, silent] = cards().map((c) =>
      clean(c).replace(/\s/g, " "),
    );
    expect(two).toContain("2 kept worktrees, 1.4 GB on disk");
    expect(one).toContain("1 kept worktree, 512 bytes on disk");
    expect(none).not.toContain("kept");
    expect(silent).not.toContain("kept");
  });

  it("lists the kept worktrees and marks those of merged and closed items", async () => {
    await render(
      state(1, {
        workers: [
          of("mac", {
            kept_worktrees: 5,
            kept_bytes: 512,
            kept: [
              {
                job: "job-1",
                lease: "lease-2",
                repo: "acme/app",
                number: 3,
                ended: "merged",
              },
              {
                job: "job-4",
                lease: "lease-5",
                repo: "acme/app",
                number: 6,
                ended: "closed",
              },
              { job: "job-7", lease: "lease-8", repo: "acme/app", number: 9 },
              {
                job: "job-10",
                lease: "lease-11",
                repo: "acme/app",
                number: 1,
                kind: "task",
              },
              { job: "job-12", lease: "lease-13" },
            ],
          }),
          of("old", { kept_worktrees: 1, kept_bytes: 512 }),
        ],
      }),
      "/workers",
    );

    const [mac, old] = cards();
    const rows = [...mac.querySelectorAll(".worktrees li")].map((li) =>
      clean(li),
    );
    expect(rows.length).toBe(5);
    expect(rows[0]).toContain("acme/app#3");
    expect(rows[0]).toContain("job-1-lease-2");
    expect(rows[0]).toContain("Safe to remove: merged");
    expect(rows[1]).toContain("Safe to remove: issue closed");
    expect(rows[2]).toContain("acme/app#9");
    expect(rows[2]).not.toContain("Safe to remove");
    expect(rows[3]).toContain("acme/app task 1");
    expect(rows[4]).toContain("Item unknown");
    expect(mac.querySelectorAll(".worktrees a").length).toBe(3);
    expect(mac.querySelector(".worktrees a")?.getAttribute("href")).toBe(
      "/items/acme/app/3",
    );
    expect(old.querySelector(".worktrees")).toBeNull();
  });

  it("lists tasks with the sessions, and counts what others use under a filter", async () => {
    const s = state(1, {
      workers: [of("mac", { slots: 4, used: 3, free: 1 }), of("server")],
      items: [item(2, "review"), { ...item(5, "review"), repo: "acme/app" }],
      leases: [lease(2), lease(5, "acme/app")],
      tasks: [
        task(7, "acme/shop"),
        { ...task(8, "acme/app"), lease: undefined },
      ],
    });
    await render(s, "/workers");

    const [mac, server] = cards().map(clean);
    expect(mac).toContain(
      "Task 7 of acme/shop: project-review, since 4 min ago",
    );
    expect(mac).toContain("acme/shop#2 review");
    expect(mac).toContain("acme/app#5 review");
    expect(mac).not.toContain("Task 8");
    expect(mac).not.toContain("used outside");
    expect(mac).not.toContain("not listed");
    expect(server).toContain("No session.");

    await TestBed.inject(Router).navigateByUrl("/workers?repo=acme%2Fapp");
    await settle();
    const [filtered] = cards().map(clean);
    expect(filtered).toContain("#5 review");
    expect(filtered).not.toContain("Task 7");
    expect(filtered).toContain("2 slots used outside this filter");
  });

  it("lists a task alone, and says what it uses for what is not listed", async () => {
    await render(
      state(1, {
        workers: [
          of("mac", { used: 1, free: 1 }),
          of("server", { used: 1, free: 1 }),
        ],
        tasks: [task(7, "acme/shop")],
      }),
      "/workers",
    );

    const [mac, server] = cards().map(clean);
    expect(mac).toContain("Task 7 of acme/shop");
    expect(mac).not.toContain("No session.");
    expect(server).toContain("1 slot used by work that is not listed");
    expect(server).not.toContain("No session.");
  });

  it("shows version, tags, user, heartbeat and refused settings", async () => {
    await render(
      state(1, {
        workers: [
          of("mac", {
            version: "v0.2.0",
            tags: ["linux", "gpu"],
            settings_current: true,
            refused_settings: [{ key: "slots", reason: "above max_slots" }],
          }),
          of("old", {
            last_seen: undefined,
            settings_current: false,
            refused_settings: [{ key: "grace", reason: "too long" }],
          }),
        ],
      }),
      "/workers",
    );

    const [mac, old] = cards().map(clean);
    expect(mac).toContain("Version v0.2.0");
    expect(mac).toContain("User alice · Tags: linux, gpu");
    expect(mac).toContain("Last heartbeat 5 s ago");
    expect(mac).toContain("Refused setting slots: above max_slots");
    expect(old).toContain("Version unknown");
    expect(old).toContain("Never seen");
    expect(old).toContain(
      "Refused setting grace of earlier settings: too long",
    );
  });

  const settingsLinks = () =>
    cards().map(
      (c) => c.querySelector("a.settings")?.getAttribute("href") ?? null,
    );
  const twoUsers = () =>
    state(1, { workers: [of("mac"), of("box", { user: "bob" })] });

  it("links to the settings of a worker for who may open them", async () => {
    await render(twoUsers(), "/workers");

    expect(settingsLinks()).toEqual([
      "/settings/workers/alice/mac/schedule",
      null,
    ]);
    element
      .querySelector<HTMLAnchorElement>("app-workers-page a.settings")!
      .click();
    // The settings load their code first.
    await vi.dynamicImportSettled();
    await settle();
    expect(TestBed.inject(Router).url).toBe(
      "/settings/workers/alice/mac/schedule",
    );
  });

  const keeping = () =>
    state(1, {
      workers: [
        of("mac", {
          kept_worktrees: 3,
          kept_bytes: 512,
          kept: [
            {
              job: "job-1",
              lease: "lease-2",
              repo: "acme/app",
              number: 3,
              ended: "merged",
            },
            { job: "job-7", lease: "lease-8", repo: "acme/app", number: 9 },
            { job: "job-4", lease: "lease-5", ended: "closed", waiting: true },
          ],
        }),
      ],
    });
  const buttons = (within: ParentNode, label: string) =>
    [...within.querySelectorAll("button")].filter((b) => clean(b) === label);
  const asked = () =>
    dispatcher.requests
      .filter((r) => r.url.pathname === "/v1/kept-remove")
      .map((r) => JSON.parse(String(r.init.body)));
  const dialog = () =>
    [...document.querySelectorAll<HTMLElement>('[role="dialog"]')].at(-1)!;

  it("offers an admin to remove kept worktrees and says what is lost", async () => {
    dispatcher.me = { user: "alice", roles: ["admin"] };
    await render(keeping(), "/workers");

    const card = cards()[0];
    expect(buttons(card, "Remove")).toHaveLength(2);
    expect(clean(card)).toContain("Removal waits for the worker");

    buttons(card, "Remove")[1].click();
    await settle(1);
    expect(clean(dialog())).toContain("job-7-lease-8 (acme/app#9)");
    expect(clean(dialog())).toContain(
      "commits that no remote has and uncommitted changes are lost",
    );
    expect(asked()).toEqual([]);
    buttons(dialog(), "Remove")[0].click();
    await settle(1);
    expect(asked()).toEqual([
      { user: "alice", worker: "mac", job: "job-7", lease: "lease-8" },
    ]);

    buttons(card, "Remove all safe")[0].click();
    await settle(1);
    expect(clean(dialog())).toContain("job-1-lease-2 (acme/app#3)");
    expect(clean(dialog())).not.toContain("job-7-lease-8");
    expect(clean(dialog())).not.toContain("are lost");
    buttons(dialog(), "Remove")[0].click();
    await settle(1);
    expect(asked()[1]).toEqual({
      user: "alice",
      worker: "mac",
      all_safe: true,
    });
  });

  it("offers no removal to an operator", async () => {
    dispatcher.me = { user: "alice", roles: ["operator"] };
    await render(keeping(), "/workers");

    expect(buttons(cards()[0], "Remove")).toHaveLength(0);
    expect(buttons(cards()[0], "Remove all safe")).toHaveLength(0);
  });

  it("links to the settings of every worker for an admin", async () => {
    dispatcher.me = { user: "alice", roles: ["admin"] };
    await render(twoUsers(), "/workers");

    expect(settingsLinks()).toEqual([
      "/settings/workers/alice/mac/schedule",
      "/settings/workers/bob/box/schedule",
    ]);
  });
});

describe("Filter", () => {
  it("holds from the control room to the board and the workers", async () => {
    await render(full(), "/?repo=acme%2Fapp");

    link("Board").click();
    await settle();
    expect(TestBed.inject(Router).url).toBe("/board?repo=acme%2Fapp");
    expect(columns().map((c) => c.heading)).toEqual(["review 1 running"]);
    expect(element.querySelector("app-board")!.textContent).toContain(
      "Merged items: 1",
    );

    link("Workers").click();
    await settle();
    expect(TestBed.inject(Router).url).toBe("/workers?repo=acme%2Fapp");
    expect(chosen("repo")).toBe("acme/app");

    await pick("repo", "All repositories", settle);
    expect(TestBed.inject(Router).url).toBe("/workers");
  });
});
