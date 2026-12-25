// @vitest-environment node
import { apply, checkMapping, type Rule } from "chernoff-faces";
import { describe, expect, it } from "vitest";

import { faceOptions, known, mapped, mapping, meanings, missing, tableGroups, tableRows, thresholds, type Metric } from "./face";

// The codes internal/face sends (face.go, count).
const served = ["quality_index", "open_tasks", "open_bugs", "urgent", "high_in_progress", "pickup", "ready_to_deploy", "errors_percent", "page_p99", "deploy_hours", "done_day", "done_week"];

describe("face", () => {
  it("has a mapping the component accepts", () => {
    expect(() => checkMapping(mapping)).not.toThrow();
  });

  it("moves features only by numbers the server sends, each explained on the page", () => {
    for (const code of mapped) expect(served).toContain(code);
    for (const key of Object.keys(mapping)) expect(meanings[key]).toBeTruthy();
  });

  it("does not smile at urgent tasks, however good the quality", () => {
    const corners = [0, 1, 2, 3].map((urgent) => apply(checkMapping(mapping), { quality_index: 85, urgent }).mouth_curve as number);
    expect(corners[0]).toBeGreaterThan(0.9);
    expect(corners[1]).toBeLessThan(0.65);
    expect(corners).toEqual([...corners].sort((a, b) => b - a));
  });

  it("reads glasses from the levels of the server", () => {
    expect(Object.keys((mapping.glasses as Rule).values!)).toEqual(["ok", "warn", "crit"]);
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
    expect(new Set(rows.map((r) => r.key)).size).toBe(rows.length);
    expect(rows.map((r) => r.key.split(":")[0]).filter((key, i, all) => key !== all[i - 1])).toEqual(Object.keys(mapping));
    const acne = rows.find((r) => r.key === "acne:open_bugs")!;
    expect(acne).toMatchObject({ label: "Открытые баги", value: "190", level: "warn", levelName: "внимание", limits: "внимание ≥ 180, плохо ≥ 250" });
    expect(acne.hint).toBe("внимание: внимание ≥ 180, плохо ≥ 250");
    const mood = rows.find((r) => r.key === "mood:quality_index")!;
    expect(mood).toMatchObject({ value: "нет данных", hint: "нет данных", levelName: "—", limits: "внимание ≤ 65, плохо ≤ 55" });
    const alarm = rows.find((r) => r.key === "alarm:urgent")!;
    expect(alarm).toMatchObject({ label: "urgent", value: "нет данных", levelName: "—", limits: "—", hint: "" });
  });

  const site = (code: string, value: number | null): Metric => ({ code, label: code, value, source: "site" });
  const drawn = (numbers: Record<string, number>) => apply(checkMapping(mapping), numbers) as Record<string, number>;

  it("is frightened by failing requests as by urgent tasks, whichever is worse", () => {
    const calm = drawn({ urgent: 0, errors_percent: 0.5 });
    expect(calm.mouth_open).toBe(0);
    expect(drawn({ urgent: 0, errors_percent: 3 })).toEqual(drawn({ urgent: 3, errors_percent: 0 }));
    expect(drawn({ urgent: 0, errors_percent: 1.5 }).mouth_open).toBeGreaterThan(0.2);
  });

  it("widens when pages are slow and grows a beard without releases; an ordinary day shows neither", () => {
    const day = drawn({ page_p99: 0.2, deploy_hours: 12 });
    expect(day.face_width).toBe(0.5);
    expect(day.beard).toBe(0);
    const widths = [0.2, 0.5, 1, 2, 9].map((page_p99) => drawn({ page_p99 }).face_width!);
    // The scale is the owner's: 0.3–2 s, by the square root (mapus#3737).
    expect(widths.map((w) => Math.round(w * 100) / 100)).toEqual([0.5, 0.67, 0.82, 1, 1]);
    expect(widths[3]).toBe(1);
    expect(widths).toEqual([...widths].sort((a, b) => a - b));
    expect(drawn({ deploy_hours: 48 }).beard).toBeGreaterThan(0.4);
    expect(drawn({ deploy_hours: 96 }).beard).toBe(1);
  });

  it("names the numbers it is silent about, and only its own", () => {
    expect(missing([site("errors_percent", null), site("page_p99", 0.2), site("done_day", null)])).toEqual(["errors_percent"]);
    expect(missing([{ ...site("errors_percent", null), label: "Ошибки сайта, %" }])).toEqual(["ошибки сайта"]);
    expect(missing([{ ...site("page_p99", null), label: "Задержка страниц (P99), с" }])).toEqual(["задержка страниц (P99)"]);
    expect(missing([])).toEqual([]);
    expect(tableRows([site("page_p99", null)]).find((r) => r.key === "face_width:page_p99")).toMatchObject({ value: "нет данных", level: undefined });
    expect(tableRows([site("page_p99", 0.2)]).find((r) => r.key === "face_width:page_p99")!.value).toBe("0,2");
  });

  it("groups the table by kinds and loses no row", () => {
    const groups = tableGroups([]);
    expect(groups.map((g) => [g.title, g.rows.map((r) => r.key)])).toEqual([
      ["Индекс качества", ["mood:quality_index"]],
      ["Задачи", ["tiredness:open_tasks", "acne:open_bugs", "alarm:urgent", "anger:high_in_progress", "hair_messy:pickup", "glasses:ready_to_deploy", "neglect:deploy_hours"]],
      ["Ошибки и задержки", ["alarm:errors_percent", "face_width:page_p99"]],
    ]);
    const keys = (rows: { key: string }[]) => rows.map((r) => r.key).sort();
    expect(keys(groups.flatMap((g) => g.rows))).toEqual(keys(tableRows([])));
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
