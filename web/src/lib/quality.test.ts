import { describe, expect, it } from "vitest";
import {
  axisLabel,
  dayLabel,
  formatDecimal,
  formatDelta,
  nearest,
  spacedLabels,
  niceRange,
  route,
  ticks,
  versionRuns,
  windowLabel,
} from "./quality";

describe("windowLabel", () => {
  it("names the last day of [from, to)", () => {
    expect(windowLabel("2026-12-04", "2026-12-18")).toBe("4–17 декабря");
    expect(windowLabel("2026-11-27", "2026-12-11")).toBe("27 ноября – 10 декабря");
    expect(windowLabel("2026-11-18", "2026-12-01")).toBe("18–30 ноября");
    expect(windowLabel("2026-12-20", "2027-01-03")).toBe("20 декабря 2026 – 2 января 2027");
  });
});

describe("day labels", () => {
  it("reads calendar days in UTC", () => {
    expect(dayLabel("2026-12-18")).toBe("18 декабря");
    expect(axisLabel("2026-12-18")).toBe("17 дек");
    expect(axisLabel("2027-01-01")).toBe("31 дек");
  });
});

describe("numbers", () => {
  it("uses a decimal comma and a dash for no value", () => {
    expect(formatDecimal(0.828)).toBe("0,828");
    expect(formatDecimal(91)).toBe("91");
    expect(formatDecimal(null)).toBe("—");
    expect(formatDecimal(0.81, 2)).toBe("0,81");
  });
  it("signs a change with a real minus", () => {
    expect(formatDelta(3)).toBe("+3");
    expect(formatDelta(-2)).toBe("−2");
    expect(formatDelta(0)).toBe("0");
  });
});

describe("scales", () => {
  it("rounds a range to whole steps with a margin", () => {
    expect(niceRange([66, 76], 5, 0, 100)).toEqual([60, 80]);
    expect(niceRange([98, 100], 5, 0, 100)).toEqual([95, 100]);
    expect(niceRange([], 5, 0, 100)).toEqual([0, 100]);
    expect(niceRange([0.5, 0.86], 0.1, 0, 1)[0]).toBeCloseTo(0.4);
  });
  it("lists ticks without float noise", () => {
    expect(ticks(60, 80, 5)).toEqual([60, 65, 70, 75, 80]);
    expect(ticks(0.4, 1, 0.2)).toEqual([0.4, 0.6, 0.8, 1]);
  });
  it("finds the nearest point", () => {
    expect(nearest([0, 10, 30], 18)).toBe(1);
    expect(nearest([0, 10, 30], 25)).toBe(2);
    expect(nearest([5], 100)).toBe(0);
  });
});

describe("versionRuns", () => {
  it("never joins two versions", () => {
    const runs = versionRuns([{ version: "v2" }, { version: "v3" }, { version: "v3" }, { version: "v2" }]);
    expect(runs.map((r) => r.length)).toEqual([1, 2, 1]);
  });
});

describe("route", () => {
  it("maps the paths of the production section", () => {
    // Vitest leaves BASE_URL at "/", so the base of the build is passed.
    expect(route("/production", "/production")).toBe("board");
    expect(route("/production/quality", "/production")).toBe("quality");
    expect(route("/production/face", "/production")).toBe("face");
    expect(route("/production/face/x", "/production")).toBe("board");
    expect(route("/production/quality/2026-12-18_14d", "/production")).toBe("board");
  });
});

describe("spacedLabels", () => {
  it("labels every point while they fit", () => {
    expect(spacedLabels([0, 100, 200], 56)).toEqual([0, 1, 2]);
  });
  it("keeps the last and skips the crowded ones", () => {
    // Weekly points far apart, then daily ones 20 px apart.
    expect(spacedLabels([0, 300, 320, 340, 360, 380, 400], 56)).toEqual([0, 3, 6]);
  });
  it("is empty for no points", () => {
    expect(spacedLabels([], 56)).toEqual([]);
  });
});
