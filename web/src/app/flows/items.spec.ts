import { TestBed, type ComponentFixture } from "@angular/core/testing";
import { By } from "@angular/platform-browser";
import { FCanvasComponent } from "@foblex/flow";
import { Router } from "@angular/router";
import { HxFlow } from "@gravionlabs/helix-flow";
import {
  Dispatcher,
  event,
  FakeSession,
  item,
  origin,
  state,
} from "../../testing/dispatcher";
import { defaultFlow } from "../../testing/flows";
import { App } from "../app";
import { appConfig } from "../app.config";
import { BROWSER } from "../auth/browser";
import { Session } from "../auth/session";
import { FETCH } from "../data/api";
import { Follower } from "../data/follower";

const lease = (number: number) => ({
  job: `job-${number}`,
  lease: `lease-${number}`,
  repo: "acme/shop",
  number,
  user: "alice",
  worker: "laptop",
  role: "implement",
  since: "2026-12-22T09:00:00Z",
  expires_at: "2026-12-22T11:00:00Z",
});
const tasks = {
  version: 1,
  steps: [{ name: "running", kind: "session" as const }],
  transitions: [],
};

let dispatcher: Dispatcher;
let fixture: ComponentFixture<App>;
let element: HTMLElement;

async function settle(): Promise<void> {
  for (let i = 0; i < 6; i++) {
    await vi.advanceTimersByTimeAsync(1);
    TestBed.tick();
  }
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
  fixture = TestBed.createComponent(App);
  element = fixture.nativeElement as HTMLElement;
  document.body.append(element);
  void TestBed.inject(Router).navigateByUrl(path);
  await vi.waitFor(() =>
    expect(
      element.querySelector("app-flow-page [data-step], app-flow-page .back"),
    ).not.toBeNull(),
  );
  await settle();
}

const clean = (e: Element) => e.textContent!.replace(/\s+/g, " ").trim();
const node = (id: string) =>
  element.querySelector(`app-flow-page [data-node-id="${id}"]`)!;
const part = (name: string) => element.querySelector(`[data-part="${name}"]`);
const itemsSwitch = () =>
  element.querySelector<HTMLInputElement>('input[name="items"]');
const graphOf = () =>
  fixture.debugElement.query(By.directive(HxFlow)).componentInstance as HxFlow;
const canvas = () =>
  fixture.debugElement.query(By.directive(FCanvasComponent))
    .componentInstance as FCanvasComponent;
const view = () => {
  const { position, scale } = canvas().transform;
  return { ...position, scale };
};

/** jsdom lays nothing out, and hx-flow fits no viewport without a size: it is given by hand. */
function laidOut(): void {
  const viewport = element.querySelector<HTMLElement>(".hx-flow-viewport")!;
  Object.defineProperty(viewport, "clientWidth", { get: () => 600 });
  Object.defineProperty(viewport, "clientHeight", { get: () => 300 });
  viewport.style.position = "absolute";
  graphOf().fit(false);
}

describe("the items on the page of a flow", () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    window.matchMedia = (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
      }) as unknown as MediaQueryList;
    vi.stubGlobal(
      "ResizeObserver",
      class {
        observe(): void {}
        unobserve(): void {}
        disconnect(): void {}
      },
    );
    dispatcher = new Dispatcher();
    dispatcher.flows = {
      version: 1,
      flows: [
        {
          name: "default",
          latest: 2,
          versions: [defaultFlow, { ...defaultFlow, version: 2 }],
        },
        { name: "plan", latest: 1, versions: [tasks] },
      ],
      routes: [],
    };
    dispatcher.snapshot = state(10, {
      items: [
        { ...item(1), title: "Save an address" },
        item(2),
        item(3, "closed_elsewhere"),
        { ...item(4), flow: { name: "default", version: 2 } },
      ],
      leases: [lease(1)],
    });
  });
  afterEach(() => {
    TestBed.inject(Follower).stop();
    element.remove();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("shows the numbers and the frame on the steps, and names them with the step", async () => {
    await render("/flows/default/1");

    expect(node("implement").getAttribute("data-state")).toBe("current");
    expect(clean(node("implement").querySelector(".running")!)).toBe(
      "1 running",
    );
    expect(node("implement").querySelector(".running .pi-spin")).not.toBeNull();
    expect(clean(node("implement").querySelector(".others")!)).toBe(
      "1 waiting",
    );
    expect(node("implement").getAttribute("aria-label")).toContain("implement");
    expect(node("implement").getAttribute("aria-label")).toContain(
      "1 running, 1 waiting",
    );
    expect(node("review").getAttribute("data-state")).toBeNull();
    expect(node("review").querySelector(".running, .others")).toBeNull();
    // Beside a step with a state, the lines still say no state.
    const lines = [
      ...element.querySelectorAll("app-flow-page .hx-flow-connection"),
    ];
    expect(lines.map((l) => l.getAttribute("aria-label"))).toContain(
      "new to implement",
    );
    for (const line of lines) {
      expect(line.getAttribute("aria-label")).not.toMatch(/\bopen\b/);
    }
    expect(
      element.querySelector("app-flow-page hx-flow")!.textContent,
    ).not.toMatch(/\bopen,|, open\b/);
    expect(clean(part("hidden")!)).toBe(
      "1 open item is in steps that are not shown.",
    );
    expect(clean(part("elsewhere")!)).toBe("1 open item follows version 2.");
    expect(part("elsewhere")!.querySelector("a")!.getAttribute("href")).toBe(
      "/flows/default/2",
    );
  });

  it("follows the state without a reload, and keeps zoom and position", async () => {
    await render("/flows/default/1");
    laidOut();
    const graph = graphOf();
    // The person has zoomed and moved; a fit would undo that.
    canvas().transform.scale = 1.5;
    canvas().transform.position = { x: -20, y: 7 };

    // The session of item 1 goes on in the next step.
    dispatcher.stream.send(event(11, "item.step_changed", { to: "review" }, 1));
    await settle();

    expect(clean(node("review").querySelector(".running")!)).toBe("1 running");
    expect(node("review").getAttribute("data-state")).toBe("current");
    expect(node("implement").getAttribute("data-state")).toBeNull();
    expect(clean(node("implement").querySelector(".others")!)).toBe(
      "1 waiting",
    );
    expect(graphOf()).toBe(graph);
    expect(view()).toEqual({ x: -20, y: 7, scale: 1.5 });
  });

  it("turns numbers and frames off by the switch, which the address keeps", async () => {
    await render("/flows/default/1");
    expect(itemsSwitch()!.checked).toBe(true);

    itemsSwitch()!.click();
    await settle();

    expect(TestBed.inject(Router).url).toBe("/flows/default/1?items=off");
    expect(
      element.querySelector('.running, .others, [data-state="current"]'),
    ).toBeNull();
    expect(part("hidden")).toBeNull();
    expect(part("elsewhere")).toBeNull();

    itemsSwitch()!.click();
    await settle();
    expect(TestBed.inject(Router).url).toBe("/flows/default/1");
    expect(node("implement").querySelector(".running")).not.toBeNull();
  });

  it("starts without numbers from an address with the switch off", async () => {
    await render("/flows/default/1?items=off&step=implement");

    expect(itemsSwitch()!.checked).toBe(false);
    expect(element.querySelector(".running, .others")).toBeNull();
    expect(part("items")).toBeNull();
  });

  it("lists the items of the chosen step, and marks it beside the running frame", async () => {
    await render("/flows/default/1?step=implement");

    const rows = [...part("items")!.querySelectorAll("a")];
    expect(rows.map(clean)).toEqual(["#1 Save an address", "#2 No title"]);
    expect(rows[0].getAttribute("href")).toBe("/items/acme/shop/1");
    expect(node("implement").getAttribute("aria-current")).toBe("true");
    expect(node("implement").getAttribute("data-state")).toBe("current");

    await TestBed.inject(Router).navigateByUrl("/flows/default/1?step=review");
    await settle();
    expect(clean(part("items")!)).toBe("Open itemsNone.");
    expect(node("review").getAttribute("aria-current")).toBe("true");
    expect(node("review").getAttribute("data-state")).toBeNull();
  });

  it("shows neither numbers nor the switch for a task flow", async () => {
    dispatcher.snapshot = state(10, {
      items: [{ ...item(1, "running"), flow: { name: "plan", version: 1 } }],
      leases: [lease(1)],
    });
    await render("/flows/plan?step=running");

    expect(itemsSwitch()).toBeNull();
    expect(
      element.querySelector(".running, .others, app-repo-filter"),
    ).toBeNull();
    expect(part("items")).toBeNull();
  });
});
