// @vitest-environment node
import { checkMapping } from "chernoff-faces";
import { describe, expect, it } from "vitest";

import { faceOptions, known, mapping, meanings, type Metric } from "./face";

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

  it("is still under less motion", () => {
    expect(faceOptions(true).transitionMs).toBe(0);
    expect(faceOptions(false).style).toBe("line");
    expect(faceOptions(false).variant).toBe("clean");
  });
});
