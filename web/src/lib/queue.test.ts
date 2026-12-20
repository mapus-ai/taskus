import { describe, expect, it } from "vitest";
import { steps } from "./queue";
import type { Card, Snapshot } from "./types";

const card = (id: string, title = id): Card => ({ id, number: id.charCodeAt(0), title, priority: "Medium" });
const board = (columns: Record<string, (string | Card)[]>, version = 1): Snapshot => ({
  version,
  loaded_at: `2026-12-20T00:00:0${version}Z`,
  counters: { done: version, day: 0, week: 0, month: 0 },
  labels: [],
  columns: Object.entries(columns).map(([status, cards]) => ({
    status,
    title: status,
    count: cards.length,
    cards: cards.map((c) => (typeof c === "string" ? card(c) : c)),
  })),
});
const ids = (s: Snapshot) => Object.fromEntries(s.columns.map((c) => [c.status, c.cards.map((k) => k.id).join("")]));

describe("steps", () => {
  it("is the new board alone when nothing or one thing changed", () => {
    const a = board({ T: ["a", "b"], D: ["c"] });
    const same = board({ T: ["a", "b"], D: ["c"] }, 2);
    expect(steps(a, same)).toEqual([same]);
    const one = board({ T: ["b"], D: ["a", "c"] }, 2);
    expect(steps(a, one)).toEqual([one]);
    const gone = board({ T: ["a"], D: ["c"] }, 2);
    expect(steps(a, gone)).toEqual([gone]);
  });

  it("moves one card per step, in the order of the new board, the new board last", () => {
    const a = board({ T: ["a", "b", "c"], R: ["x"], D: [] });
    const next = board({ T: [], R: ["b", "x"], D: ["c", "a"] }, 2);
    const got = steps(a, next);
    expect(got.map(ids)).toEqual([
      { T: "ac", R: "bx", D: "" },
      { T: "a", R: "bx", D: "c" },
      { T: "", R: "bx", D: "ca" },
    ]);
    expect(got.at(-1)).toBe(next);
  });

  it("fades the leaving cards together first", () => {
    const a = board({ T: ["a", "b", "g"], D: ["h"] });
    const next = board({ T: ["b"], D: ["a"] }, 2);
    expect(steps(a, next).map(ids)).toEqual([
      { T: "ab", D: "" },
      { T: "b", D: "a" },
    ]);
  });

  it("lands a card by its neighbour in the new board, or at the end", () => {
    const a = board({ T: ["a", "b"], D: ["x", "y", "z"] });
    const next = board({ T: [], D: ["x", "b", "y", "z", "a"] }, 2);
    expect(steps(a, next).map(ids)).toEqual([
      { T: "a", D: "xbyz" },
      { T: "", D: "xbyza" },
    ]);
    // No neighbour of the new board there yet: the card lands at the end.
    const c = board({ T: ["a", "b"], D: [] });
    const n2 = board({ T: [], D: ["b", "a"] }, 2);
    expect(steps(c, n2).map(ids)[0]).toEqual({ T: "a", D: "b" });
  });

  it("lands right after the nearest neighbour above, not a farther one", () => {
    const a = board({ T: ["b"], D: ["x", "y"] });
    const next = board({ T: [], D: ["x", "y", "b"] }, 2);
    const c = board({ T: ["a", "b"], D: ["x", "y"] });
    const n2 = board({ T: [], D: ["x", "y", "b", "a"] }, 2);
    expect(steps(c, n2).map(ids)[0]).toEqual({ T: "a", D: "xyb" });
    expect(steps(a, next)).toEqual([next]);
  });

  it("puts a card with no neighbour yet after the cards still there", () => {
    // q leaves D only after a lands there: a goes after q, not before.
    const a = board({ T: ["a"], D: ["q"], X: [] });
    const next = board({ D: ["a"], X: ["q"], T: [] }, 2);
    expect(steps(a, next).map(ids)[0]).toEqual({ D: "qa", X: "", T: "" });
  });

  it("keeps counts true and flies a card with its new details", () => {
    const a = board({ T: ["a", "b"], D: [] });
    const next = board({ T: [], D: [card("a", "A2"), card("b", "B2")] }, 2);
    const [first] = steps(a, next);
    expect(first!.columns.map((c) => c.count)).toEqual([1, 1]);
    expect(first!.columns[1]!.cards[0]!.title).toBe("A2");
    expect(first!.version).toBe(2);
  });

  it("leaves a card that is new on the board to the last step", () => {
    const a = board({ T: ["a", "b"], D: [] });
    const next = board({ T: ["n"], D: ["a", "b"] }, 2);
    const got = steps(a, next);
    expect(got.map(ids)[0]).toEqual({ T: "b", D: "a" });
    expect(got.at(-1)).toBe(next);
  });
});
