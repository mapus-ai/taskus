// @vitest-environment node
import { apply, checkMapping } from "chernoff-faces";
import { describe, expect, it } from "vitest";

import { faceOptions, known, mapping, meanings, tableRows, thresholds, type Metric } from "./face";

// The codes internal/face sends (face.go, count).
const served = ["quality_index", "open_tasks", "open_bugs", "urgent", "high_in_progress", "pickup", "ready_to_deploy", "done_day", "done_week"];

describe("face", () => {
  it("has a mapping the component accepts", () => {
    expect(() => checkMapping(mapping)).not.toThrow();
  });

  it("moves features only by numbers the server sends, each explained on the page", () => {
    for (const [key, rule] of Object.entries(mapping)) {
      expect(served).toContain(rule.metric);
      expect(meanings[key]).toBeTruthy();
    }
  });

  it("does not smile at urgent tasks, however good the quality", () => {
    const corners = [0, 1, 2, 3].map((urgent) => apply(checkMapping(mapping), { quality_index: 85, urgent }).mouth_curve as number);
    expect(corners[0]).toBeGreaterThan(0.9);
    expect(corners[1]).toBeLessThan(0.65);
    expect(corners).toEqual([...corners].sort((a, b) => b - a));
  });

  it("reads glasses from the levels of the server", () => {
    expect(Object.keys(mapping.glasses!.values!)).toEqual(["ok", "warn", "crit"]);
  });

  it("leaves out numbers that have not loaded", () => {
    const ms: Metric[] = [
      { code: "quality_index", label: "Индекс", value: null, source: "quality" },
      { code: "open_bugs", label: "Баги", value: 142, level: "ok", source: "board" },
    ];
    expect(known(ms)).toEqual([{ code: "open_bugs", label: "Баги", value: 142, level: "ok" }]);
  });

  it("says where the norm ends", () => {
    const bugs: Metric = { code: "open_bugs", label: "Баги", value: 142, level: "ok", source: "board", warn: 180, crit: 250 };
    const index: Metric = { code: "quality_index", label: "Индекс", value: 71, level: "ok", source: "quality", warn: 65, crit: 55, lower_is_worse: true };
    expect(thresholds(bugs)).toBe("внимание ≥ 180, плохо ≥ 250");
    expect(thresholds(index)).toBe("внимание ≤ 65, плохо ≤ 55");
    expect(thresholds({ code: "done_day", label: "Сделано", value: 3, source: "board" })).toBe("");
    expect(thresholds(undefined)).toBe("");
  });

  it("builds the table: one row per feature, level and thresholds, dashes where none", () => {
    const rows = tableRows([
      { code: "open_bugs", label: "Открытые баги", value: 190, level: "warn", source: "board", warn: 180, crit: 250 },
      { code: "quality_index", label: "Индекс качества", value: null, source: "quality", warn: 65, crit: 55, lower_is_worse: true },
    ]);
    expect(rows.map((r) => r.key)).toEqual(Object.keys(mapping));
    const acne = rows.find((r) => r.key === "acne")!;
    expect(acne).toMatchObject({ label: "Открытые баги", value: "190", level: "warn", levelName: "внимание", limits: "внимание ≥ 180, плохо ≥ 250" });
    expect(acne.hint).toBe("внимание: внимание ≥ 180, плохо ≥ 250");
    const mood = rows.find((r) => r.key === "mood")!;
    expect(mood).toMatchObject({ value: "—", levelName: "—", limits: "внимание ≤ 65, плохо ≤ 55" });
    const alarm = rows.find((r) => r.key === "alarm")!;
    expect(alarm).toMatchObject({ label: "urgent", value: "—", levelName: "—", limits: "—", hint: "" });
  });

  it("is still under less motion", () => {
    expect(faceOptions(true).transitionMs).toBe(0);
    expect(faceOptions(false).style).toBe("line");
    expect(faceOptions(false).variant).toBe("clean");
    expect(faceOptions(false).tooltips).toBe(false);
  });

  it("is alive: blinks, glances and yawns at the component's own pace", () => {
    expect(faceOptions(false).life).toBe(true);
  });
});
