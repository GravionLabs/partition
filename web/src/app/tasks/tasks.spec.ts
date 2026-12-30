import { TestBed } from "@angular/core/testing";
import { Router } from "@angular/router";
import {
  Dispatcher,
  FakeSession,
  origin,
  state,
} from "../../testing/dispatcher";
import { App } from "../app";
import { appConfig } from "../app.config";
import { BROWSER } from "../auth/browser";
import { Session } from "../auth/session";
import { FETCH } from "../data/api";
import { Follower } from "../data/follower";
import type { ReadState, ReadTask } from "../data/read";
import './tasks-page';
import { chosen, pick } from '../../testing/select';

let dispatcher: Dispatcher;
let element: HTMLElement;

async function settle(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  TestBed.tick();
  await vi.advanceTimersByTimeAsync(0);
}

async function render(snapshot: ReadState, path = "/tasks"): Promise<void> {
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
  document.body.append(element);
  void TestBed.inject(Router).navigateByUrl(path);
  await settle(1);
  await settle(1);
}

const ago = (days: number) =>
  new Date(
    Date.parse("2026-12-22T10:00:00Z") - days * 86_400_000,
  ).toISOString();

const task = (number: number, more: Partial<ReadTask> = {}): ReadTask => ({
  repo: "acme/shop",
  number,
  kind: "observe",
  user: "alice",
  step: "done",
  sessions_used: 1,
  flow: { name: "observe", version: 1 },
  requested_at: ago(number / 100),
  ended_at: ago(1),
  ...more,
});

const clean = (e: Element) => e.textContent!.replace(/\s+/g, " ").trim();
const list = (name: string) =>
  [
    ...element.querySelectorAll(`app-tasks-page ul[aria-label="${name}"] > li`),
  ] as HTMLElement[];
const numbers = (name: string) =>
  list(name).map((li) => Number(li.dataset["task"]));
const row = (number: number) =>
  element.querySelector<HTMLElement>(
    `app-tasks-page li[data-task="${number}"]`,
  )!;

const running = task(1, {
  step: "running",
  kind: "plan",
  ended_at: undefined,
  requested_at: ago(40),
  lease: {
    job: "job-1",
    lease: "lease-1",
    repo: "acme/shop",
    number: 1,
    user: "alice",
    worker: "mac",
    role: "plan",
    since: ago(40),
    expires_at: ago(-1),
  },
});
const waiting = task(2, {
  step: "running",
  ended_at: undefined,
  requested_at: ago(50),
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

describe("Tasks", () => {
  it("lists running and waiting tasks with kind, repository, worker and age, whatever the period", async () => {
    await render(state(1, { tasks: [running, waiting] }));

    expect(numbers("Running and waiting")).toEqual([1, 2]);
    expect(clean(row(1))).toContain("Task 1: plan");
    expect(clean(row(1))).toContain("Running");
    expect(clean(row(1))).toContain(
      "acme/shop · Worker alice / mac · Requested 40 d ago",
    );
    expect(clean(row(2))).toContain("Waiting");
    // Only the running one turns.
    const icon = (n: number) => row(n).querySelector("hx-tag .hx-tag-icon")!.className;
    expect(icon(1).split(' ')).toEqual(expect.arrayContaining(['pi-spinner', 'pi-spin']));
    expect(row(1).querySelector("hx-tag")!.className).toContain("info");
    expect(icon(2)).not.toContain("pi-spin");
    expect(clean(row(2))).toContain("No worker yet · Requested 50 d ago");
    expect(element.querySelector("app-tasks-page code")).toBeNull();
  });

  it("lists ended tasks of the period, the newest first, those without a time last", async () => {
    const tasks = [
      task(1, { ended_at: ago(3) }),
      task(2, { step: "failed", ended_at: ago(1) }),
      task(3, { step: "dropped", ended_at: ago(2) }),
      task(4, { ended_at: undefined }),
      task(5, { ended_at: ago(20) }),
      task(6, { ended_at: ago(40) }),
    ];
    await render(state(1, { tasks }));
    expect(numbers("Ended")).toEqual([2, 3, 1, 4]);

    expect(chosen("days")).toBe("Last 7 days");
    await pick("days", "Last 30 days", () => settle(1));
    await settle(1);
    expect(TestBed.inject(Router).url).toBe("/tasks?days=30");
    expect(numbers("Ended")).toEqual([2, 3, 1, 5, 4]);
  });

  it("shows the reason of a failed task", async () => {
    await render(
      state(1, {
        tasks: [
          task(1, { step: "failed", reason: "the session failed" }),
          task(2, { step: "failed" }),
        ],
      }),
    );

    expect(clean(row(1))).toContain("the session failed");
    expect(clean(row(2))).toContain("No reason was recorded.");
  });

  it("links to what a task wrote, and says when nothing is recorded", async () => {
    await render(
      state(1, {
        tasks: [
          task(1, {
            wrote: [
              { type: "issue", number: 7 },
              { type: "pull", number: 8 },
            ],
          }),
          task(2),
          task(3, { step: "failed" }),
        ],
      }),
    );

    const links = [...row(1).querySelectorAll("a")];
    expect(
      links.map((a) => [clean(a), a.getAttribute("href"), a.target]),
    ).toEqual([
      ["issue #7", "https://github.com/acme/shop/issues/7", "_blank"],
      ["pull request #8", "https://github.com/acme/shop/pull/8", "_blank"],
    ]);
    expect(clean(row(2))).toContain("Nothing it wrote is recorded.");
    expect(clean(row(3))).not.toContain("Nothing it wrote is recorded.");
  });

  it("shows the command of an ended task and copies it", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    await render(state(1, { tasks: [task(3)] }));

    const command = "partition task show 'acme/shop#task-3'";
    expect(row(3).querySelector("code")!.textContent).toBe(command);
    const button = row(3).querySelector("button")!;
    expect(clean(button)).toBe("Copy");
    button.click();
    await settle();
    expect(writeText).toHaveBeenCalledWith(command);
    expect(clean(button)).toBe("Copied");
  });

  it("says what each kind is for and names an unknown one only", async () => {
    await render(state(1, { tasks: [task(1), task(2, { kind: "toString" })] }));

    expect(clean(row(1))).toContain("Looks at a period and reports");
    expect(clean(row(2))).toContain("Task 2: toString");
    expect(row(2).querySelectorAll("p.muted")).toHaveLength(2);
  });

  it("opens a task that is older than the period and of another repository filter", async () => {
    const tasks = [task(1), task(9, { step: "failed", ended_at: ago(90) })];
    await render(state(1, { tasks }), "/tasks/acme/shop/9?repo=acme%2Fother");

    expect(numbers("Ended")).toEqual([9]);
    expect(row(9).classList).toContain("opened");
  });

  it("says that the state names no such task", async () => {
    await render(state(1, { tasks: [task(1)] }), "/tasks/acme/shop/5");

    expect(clean(element.querySelector("app-tasks-page")!)).toContain(
      "The state names no such task.",
    );
    expect(element.querySelector("app-tasks-page .opened")).toBeNull();
  });
});
