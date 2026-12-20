import { describe, expect, it } from "vitest";
import { landingNeighbour, moves, scrollDelta, withinReach } from "./follow";
import type { Card, Snapshot } from "./types";

const card = (id: string): Card => ({ id, number: id.charCodeAt(0), title: id, priority: "Medium" });
const board = (columns: Record<string, string[]>): Snapshot => ({
  version: 1,
  loaded_at: "2026-12-20T00:00:00Z",
  counters: { done: 0, day: 0, week: 0, month: 0 },
  columns: Object.entries(columns).map(([status, ids]) => ({
    status,
    title: status,
    count: ids.length,
    cards: ids.map(card),
  })),
  labels: [],
});

describe("moves", () => {
  it("finds cards that changed column, not new, gone or reordered ones", () => {
    const shown = board({ Todo: ["a", "b", "c"], Ready: ["d"], Done: ["e"] });
    const next = board({ Todo: ["c", "a"], Ready: ["d", "b", "n"], Done: [] });
    expect(moves(shown, next)).toEqual([{ id: "b", to: "Ready", index: 1 }]);
  });
});

describe("landingNeighbour", () => {
  const shown = board({ Todo: ["a"], Ready: ["d", "f", "g"], Done: [] });
  it("is the card that stays right below the landing spot", () => {
    const next = board({ Todo: [], Ready: ["d", "a", "f", "g"], Done: [] });
    expect(landingNeighbour(shown, next, { id: "a", to: "Ready", index: 1 })).toEqual({ id: "f", above: true });
  });
  it("skips cards that are new or moving too", () => {
    const next = board({ Todo: [], Ready: ["d", "a", "x", "f"], Done: [] });
    expect(landingNeighbour(shown, next, { id: "a", to: "Ready", index: 1 })).toEqual({ id: "f", above: true });
  });
  it("is the card above when the card lands at the end", () => {
    const next = board({ Todo: [], Ready: ["d", "f", "g", "a"], Done: [] });
    expect(landingNeighbour(shown, next, { id: "a", to: "Ready", index: 3 })).toEqual({ id: "g", above: false });
  });
  it("is none for a column that had nothing", () => {
    const next = board({ Todo: [], Ready: ["d", "f", "g"], Done: ["a"] });
    expect(landingNeighbour(shown, next, { id: "a", to: "Done", index: 0 })).toBeNull();
  });
});

describe("scrollDelta", () => {
  it("does not move what is already in view", () => {
    expect(scrollDelta(100, 300, 900, 80)).toBe(0);
  });
  it("brings a spot below the view up to the margin", () => {
    expect(scrollDelta(1500, 1620, 900, 80)).toBe(800);
  });
  it("brings a spot above the view down to the margin", () => {
    expect(scrollDelta(-400, -280, 900, 80)).toBe(-480);
  });
  it("shows the start of a span longer than the view", () => {
    expect(scrollDelta(1000, 3000, 900, 80)).toBe(920);
  });
});

describe("withinReach", () => {
  it("follows up to one and a half screens either way", () => {
    expect(withinReach(0, 900)).toBe(true);
    expect(withinReach(1350, 900)).toBe(true);
    expect(withinReach(-1350, 900)).toBe(true);
    expect(withinReach(1351, 900)).toBe(false);
    expect(withinReach(-25000, 900)).toBe(false);
  });
});
