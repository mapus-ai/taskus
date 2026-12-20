import { describe, expect, it } from "vitest";
import cases from "./diff-cases.json";
import { applyChange, retryDelay, withHead } from "./events";
import type { Card, Column, Snapshot } from "./types";

const card = (id: string, title = id): Card => ({ id, number: id.charCodeAt(0), title, priority: "Medium" });
const cols = (spec: Record<string, string>): Column[] =>
  Object.entries(spec).map(([status, ids]) => ({
    status,
    title: status,
    count: ids.length,
    cards: [...ids].map((id) => card(id)),
  }));
const ids = (c: Column[] | null) => c && Object.fromEntries(c.map((k) => [k.status, k.cards.map((x) => x.id).join("")]));

describe("applyChange", () => {
  const board = cols({ T: "abc", R: "x", D: "" });

  it("removes, adds and moves by the card above", () => {
    expect(ids(applyChange(board, "card.removed", { id: "b", from: "T" }))).toEqual({ T: "ac", R: "x", D: "" });
    expect(ids(applyChange(board, "card.added", { card: card("n"), to: "D" }))).toEqual({ T: "abc", R: "x", D: "n" });
    expect(ids(applyChange(board, "card.added", { card: card("n"), to: "T", after: "a" }))).toEqual({
      T: "anbc",
      R: "x",
      D: "",
    });
    expect(ids(applyChange(board, "card.moved", { card: card("c"), from: "T", to: "R" }))).toEqual({
      T: "ab",
      R: "cx",
      D: "",
    });
    expect(ids(applyChange(board, "card.moved", { card: card("c"), from: "T", to: "T" }))).toEqual({
      T: "cab",
      R: "x",
      D: "",
    });
    expect(ids(applyChange(board, "card.moved", { card: card("a"), from: "T", to: "T", after: "c" }))).toEqual({
      T: "bca",
      R: "x",
      D: "",
    });
  });

  it("keeps counts true and carries the new details", () => {
    const got = applyChange(board, "card.moved", { card: card("a", "A2"), from: "T", to: "D" })!;
    expect(got.map((c) => c.count)).toEqual([2, 1, 1]);
    expect(got[2]!.cards[0]!.title).toBe("A2");
    const upd = applyChange(board, "card.updated", { card: card("b", "B2") })!;
    expect(upd[0]!.cards[1]!.title).toBe("B2");
    // Untouched columns are the same objects (Svelte keeps them still).
    expect(upd[1]).toBe(board[1]);
  });

  it("is null for a change that does not fit the board", () => {
    expect(applyChange(board, "card.removed", { id: "q" })).toBeNull();
    expect(applyChange(board, "card.removed", {})).toBeNull();
    expect(applyChange(board, "card.updated", { card: card("q") })).toBeNull();
    expect(applyChange(board, "card.added", { card: card("a"), to: "D" })).toBeNull();
    expect(applyChange(board, "card.moved", { card: card("q"), to: "D" })).toBeNull();
    expect(applyChange(board, "card.moved", { card: card("a"), to: "Nope" })).toBeNull();
    expect(applyChange(board, "card.moved", { card: card("a"), to: "R", after: "zz" })).toBeNull();
  });
});

describe("withHead", () => {
  const base: Snapshot = {
    version: 1,
    loaded_at: "2026-12-20T00:00:00Z",
    counters: { done: 1, day: 0, week: 0, month: 0 },
    columns: cols({ T: "a" }),
    labels: [{ name: "bug", title: "Баг", color: "#c62828" }],
    latest: "a",
  };
  it("takes version, time, counters and latest from the head, labels from the board", () => {
    const columns = cols({ T: "ab" });
    const next = withHead(base, columns, {
      version: 2,
      loaded_at: "2026-12-20T00:01:00Z",
      counters: { done: 2, day: 1, week: 1, month: 1 },
      latest: "b",
    });
    expect(next).toEqual({ ...base, version: 2, loaded_at: "2026-12-20T00:01:00Z", counters: { done: 2, day: 1, week: 1, month: 1 }, latest: "b", columns });
    const none = withHead(base, columns, { version: 2, loaded_at: "x", counters: base.counters });
    expect("latest" in none).toBe(false);
  });
});

// The changes the server's Diff gives (internal/board, TestDiffCasesForThePage)
// played here give the server's next board.

describe("the server's diffs", () => {
  it("play to the next board", () => {
    expect(cases.length).toBe(30);
    for (const c of cases as { old: Column[]; next: Column[]; events: { name: string; data: object }[] }[]) {
      let board: Column[] | null = c.old;
      for (const e of c.events) {
        board = applyChange(board!, e.name as "card.moved", e.data);
        expect(board).not.toBeNull();
      }
      expect(board).toEqual(c.next);
    }
  });
});

describe("retryDelay", () => {
  it("starts at 5 s and doubles up to a minute", () => {
    expect([1, 2, 3, 4, 5, 6, 20].map((n) => retryDelay(n, 0.5))).toEqual([5_000, 10_000, 20_000, 40_000, 60_000, 60_000, 60_000]);
  });
  it("spreads pages by a fifth", () => {
    expect(retryDelay(1, 0)).toBe(4_500);
    expect(retryDelay(1, 1)).toBe(5_500);
    expect(retryDelay(4, 1)).toBe(44_000);
  });
});
