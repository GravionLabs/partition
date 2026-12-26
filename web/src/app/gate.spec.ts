import { signal, type WritableSignal } from "@angular/core";
import { TestBed } from "@angular/core/testing";
import { afterEach, describe, expect, it } from "vitest";
import { Session } from "./auth/session";
import { Follower } from "./data/follower";
import { StateStore } from "./data/state.store";
import { Gate } from "./gate";

describe("the gate", () => {
  let view: WritableSignal<string>;

  async function render(first: string) {
    view = signal(first);
    TestBed.configureTestingModule({
      providers: [
        { provide: StateStore, useValue: { view, sub: signal("sub-1") } },
        { provide: Session, useValue: {} },
        { provide: Follower, useValue: {} },
      ],
    });
    const fixture = TestBed.createComponent(Gate);
    await fixture.whenStable();
    return fixture;
  }

  afterEach(() => TestBed.resetTestingModule());

  it.each([
    ["signedOut", ["Sign in"]],
    ["ended", ["Sign in again"]],
    ["unlinked", ["Copy id", "Try again", "Sign out"]],
    ["unreachable", ["Try now"]],
  ])("has the buttons of the library when %s", async (state, labels) => {
    const element: HTMLElement = (await render(state)).nativeElement;
    const buttons = [...element.querySelectorAll("button")];
    expect(buttons.map((b) => b.textContent!.trim())).toEqual(labels);
    // The class the button directive of the library puts on its host.
    expect(buttons.filter((b) => !b.classList.contains("hx-button"))).toEqual(
      [],
    );
  });
});
