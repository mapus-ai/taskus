import { describe, expect, it } from "vitest";
import {
  formatCount,
  digitSlots,
  isNewer,
  isStale,
  issueRef,
  priorityInfo,
  progressPercent,
} from "./board";
import type { Snapshot } from "./types";

describe("priorityInfo", () => {
  it("maps the organization field", () => {
    expect(priorityInfo("Urgent")).toEqual({ key: "urgent", label: "срочный" });
    expect(priorityInfo("Low").key).toBe("low");
  });
  it("reads an unknown value as medium", () => {
    expect(priorityInfo("P0").key).toBe("medium");
  });
});

describe("issueRef", () => {
  it("omits the main repository", () => {
    expect(issueRef({ number: 3287 })).toBe("#3287");
    expect(issueRef({ number: 250, repo: "datus" })).toBe("datus#250");
  });
});

describe("progressPercent", () => {
  it.each([
    [{ done: 0, total: 5 }, 0],
    [{ done: 2, total: 5 }, 40],
    [{ done: 5, total: 5 }, 100],
    [{ done: 7, total: 5 }, 100],
    [{ done: 1, total: 0 }, 0],
    [{ done: 1, total: 3 }, 33],
  ])("%o -> %i", (p, want) => {
    expect(progressPercent(p)).toBe(want);
  });
});

describe("formatCount", () => {
  it("groups thousands with a narrow no-break space", () => {
    expect(formatCount(1539)).toBe("1 539");
    expect(formatCount(31)).toBe("31");
  });
});

describe("isStale", () => {
  const now = new Date("2026-12-19T21:00:00Z");
  it("is fresh within five minutes", () => {
    expect(isStale("2026-12-19T20:56:00Z", now)).toBe(false);
  });
  it("is stale after five minutes or when the time is broken", () => {
    expect(isStale("2026-12-19T20:54:59Z", now)).toBe(true);
    expect(isStale("nonsense", now)).toBe(true);
  });
});

describe("isNewer", () => {
  const snap = (version: number, loaded_at: string): Snapshot => ({
    version,
    loaded_at,
    counters: { done: 0, day: 0, week: 0, month: 0 },
    columns: [],
    labels: [],
  });
  it("applies the first answer, a new version or a new load time", () => {
    expect(isNewer(null, snap(1, "a"))).toBe(true);
    expect(isNewer(snap(1, "a"), snap(2, "a"))).toBe(true);
    expect(isNewer(snap(1, "a"), snap(1, "b"))).toBe(true);
    expect(isNewer(snap(1, "a"), snap(1, "a"))).toBe(false);
  });
});


describe("digitSlots", () => {
  it("numbers digits from the right and keys separators by place", () => {
    expect(digitSlots("1 539")).toEqual([
      { key: "d3", char: "1", place: 3 },
      { key: "s3", char: " ", place: -1 },
      { key: "d2", char: "5", place: 2 },
      { key: "d1", char: "3", place: 1 },
      { key: "d0", char: "9", place: 0 },
    ]);
  });
  it("keeps the keys of the low digits when the count grows by an order", () => {
    const keys = (t: string) => digitSlots(t).map((s) => s.key);
    expect(keys("99")).toEqual(["d1", "d0"]);
    expect(keys("100")).toEqual(["d2", "d1", "d0"]);
    expect(digitSlots("0")).toEqual([{ key: "d0", char: "0", place: 0 }]);
  });
});
