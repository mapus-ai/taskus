import { describe, expect, it } from "vitest";
import {
  chipBackground,
  chipBorder,
  initial,
  safeColor,
  columnAccent,
  formatCount,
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

describe("columnAccent", () => {
  it("has a color per status and grey otherwise", () => {
    expect(columnAccent("Done")).toBe("#1a7f37");
    expect(columnAccent("Archive")).toBe("#8c959f");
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

describe("chipBackground", () => {
  it("fades a hex color and refuses anything else", () => {
    expect(chipBackground("#c62828")).toBe("#c628281f");
    expect(chipBackground("red; background:url(x)")).toBe("transparent");
  });
});

describe("safeColor and chipBorder", () => {
  it("pass a hex color and replace anything else", () => {
    expect(safeColor("#1f7a5c")).toBe("#1f7a5c");
    expect(safeColor("url(x)")).toBe("#5d6b78");
    expect(chipBorder("#1f7a5c")).toBe("#1f7a5c59");
  });
});

describe("initial", () => {
  it("takes the first letter", () => {
    expect(initial("Роман")).toBe("Р");
    expect(initial("  тимлид Леонид")).toBe("Т");
    expect(initial("")).toBe("");
  });
});
