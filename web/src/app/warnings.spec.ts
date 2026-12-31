import { differingWarning, redBasesWarning, warningsWords } from "./warnings";
import type { ReadRedBase, ReadWorker } from "./data/read";

const red: ReadRedBase = {
  repo: "acme/shop",
  branch: "main",
  commit: "abc",
  since: "2026-12-22T09:00:00Z",
};

const worker = (
  name: string,
  version_differs: boolean,
  user = "alice",
): ReadWorker =>
  ({ user, name, version: "v1.3.0", version_differs }) as unknown as ReadWorker;

describe("redBasesWarning", () => {
  it("names the one red base by its repository", () => {
    expect(redBasesWarning([red])).toEqual({
      words: "The base of acme/shop is red",
      detail: "acme/shop: main",
    });
  });

  it("counts more red bases and names each of them in the detail", () => {
    expect(redBasesWarning([red, { ...red, repo: "acme/web" }])).toEqual({
      words: "2 bases are red",
      detail: "acme/shop: main, acme/web: main",
    });
  });

  it("is none without a red base", () => {
    expect(redBasesWarning([])).toBeNull();
  });
});

describe("differingWarning", () => {
  it("names the one worker of another version and its version", () => {
    expect(
      differingWarning([worker("mac", true), worker("server", false)]),
    ).toEqual({
      words: "mac runs another version",
      detail: "mac: v1.3.0",
    });
  });

  it("names the user of workers whose names are the same", () => {
    expect(
      differingWarning([
        worker("mac", true),
        worker("mac", false, "bob"),
        worker("server", true),
      ]),
    ).toEqual({
      words: "alice/mac, server run another version",
      detail: "alice/mac: v1.3.0, server: v1.3.0",
    });
  });

  it("says unknown for a version that a worker does not name", () => {
    const unnamed = {
      ...worker("mac", true),
      version: undefined,
    } as unknown as ReadWorker;
    expect(differingWarning([unnamed])?.detail).toBe("mac: unknown");
  });

  it("is none when every worker runs the version of the dispatcher", () => {
    expect(differingWarning([worker("mac", false)])).toBeNull();
    expect(differingWarning([])).toBeNull();
  });
});

describe("warningsWords", () => {
  it("says the number with the warning in its singular or plural", () => {
    expect(warningsWords(1)).toBe("1 warning, open the list");
    expect(warningsWords(2)).toBe("2 warnings, open the list");
  });
});
