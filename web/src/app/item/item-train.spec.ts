import { TestBed } from "@angular/core/testing";
import type { ReadItemTrain } from "../data/read";
import { ItemTrain } from "./item-train";

function render(train: ReadItemTrain): HTMLElement {
  const fixture = TestBed.createComponent(ItemTrain);
  fixture.componentRef.setInput("train", train);
  fixture.detectChanges();
  return fixture.nativeElement as HTMLElement;
}

const text = (page: HTMLElement) => page.textContent!.replace(/\s+/g, " ").trim();

describe("the merge train of an item", () => {
  it("names the train it is on and links its CI run", () => {
    const page = render({
      base: "main",
      number: 3,
      state: "testing",
      ci_url: "https://github.com/acme/shop/actions/runs/7",
    });
    expect(text(page)).toBe("On merge train 3 of main, which is testing. CI run of the train");
    expect(page.querySelector("a")!.getAttribute("href")).toBe(
      "https://github.com/acme/shop/actions/runs/7",
    );
  });

  it("says why it waits for the next one", () => {
    const page = render({ base: "main", state: "waiting", reason: "Train 2 runs." });
    expect(text(page)).toBe("Waits for the next merge train of main. Train 2 runs.");
    expect(page.querySelector("a")).toBeNull();
  });

  it("says why it is on none, with the reason of the train", () => {
    expect(
      text(render({ base: "main", number: 4, reason: "The checks failed twice." })),
    ).toBe("On no merge train; it was on merge train 4 of main. The checks failed twice.");
    expect(text(render({ base: "main", reason: "No workflow runs." }))).toBe(
      "On no merge train. No workflow runs.",
    );
    expect(text(render({}))).toBe(
      "On no merge train yet: it gets on once a merge of it would be made now.",
    );
  });

  it("links no address that is not of the web", () => {
    expect(render({ ci_url: "javascript:alert(1)" }).querySelector("a")).toBeNull();
  });
});
