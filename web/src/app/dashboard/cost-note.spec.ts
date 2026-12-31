import { costNote } from "./cost-note";

const cost = (sessions: number, sessions_with_cost: number) => ({
  usd: 1,
  sessions,
  sessions_with_cost,
});

describe("costNote", () => {
  it("says the cost is a lower bound only where a session has no known cost", () => {
    expect(costNote(cost(6, 5), false)).toContain(
      "The cost is a lower bound: it is known for 5 of 6 sessions. The share",
    );
    expect(costNote(cost(6, 6), false)).toContain(
      "The cost is known for all 6 sessions. The share",
    );
    expect(costNote(cost(6, 6), false)).not.toContain("lower bound");
  });

  it("says nothing about the cost without sessions", () => {
    expect(costNote(cost(0, 0), false)).toMatch(/^The share of slots/);
  });

  it("names the repository only when the page counts one", () => {
    expect(costNote(cost(2, 2), true)).toContain(
      "each worker, and counts the sessions of this repository only. Today",
    );
  });
});
