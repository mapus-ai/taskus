// The face of the board (mapus#3416, steps Ш7 and Ш10): a Chernoff face
// (github.com/juks/chernoff-faces) whose features follow the numbers of the
// board and the quality reports. The server counts the state
// (internal/face): the "status" event of /events and GET /api/status; the
// "face.event" events are one-off news the face reacts to briefly.
//
// The style is the owner's choice of 22.12.2026: «Используй на сайте стиль
// man line clean».

import type { FaceEvent as ComponentEvent, FaceOptions, Mapping, MetricInput } from "chernoff-faces";

export type Level = "ok" | "warn" | "crit";

export interface Metric {
  code: string;
  label: string;
  // null while its source has not loaded.
  value: number | null;
  level?: Level;
  source: "board" | "quality";
  // The thresholds of the level (config face.levels); none without a level.
  warn?: number;
  crit?: number;
  lower_is_worse?: boolean;
}

export type FaceEvent = ComponentEvent;

export interface Status {
  version: number;
  at: string;
  metrics: Metric[];
  events: FaceEvent[];
}

// What each number moves. Domains are set by the live numbers of 22.12.2026
// (376 open tasks, 142 bugs, 13 important in progress, 17 in Pickup, 6
// waiting for release, index 71): a usual day keeps the face calm, and it
// changes visibly well before the levels of the config turn red.
export const mapping: Mapping = {
  mood: { metric: "quality_index", domain: [55, 85] },
  tiredness: { metric: "open_tasks", domain: [250, 600], curve: "sqrt" },
  anger: { metric: "high_in_progress", domain: [10, 30] },
  alarm: { metric: "urgent", domain: [0, 3] },
  neglect: { metric: "ready_to_deploy", domain: [0, 30] },
  hair_messy: { metric: "pickup", domain: [0, 60] },
  acne: { metric: "open_bugs", domain: [100, 300], max: 8 },
  glasses: { metric: "quality_index", values: { ok: null, warn: "light", crit: "dark" } },
};

// What each expression means on the page of the face, in words.
export const meanings: Record<string, string> = {
  mood: "Настроение: ниже индекс — грустнее",
  tiredness: "Усталость: тяжёлые веки, мешки под глазами",
  anger: "Хмурится: брови сведены",
  alarm: "Тревога: брови вверх, рот открыт",
  neglect: "Запущенность: отрастают волосы и борода",
  hair_messy: "Растрёпанные волосы",
  acne: "Прыщи",
  glasses: "Очки: светлые при «внимании», тёмные при «всё плохо»",
};

export const caption = "тимлид Леонид";

// The face's settings; `still` (less motion) makes changes instant. It blinks,
// glances aside and yawns when tired (mapus#3420); the component itself keeps
// it still under less motion, in a hidden tab and out of view. No hints
// over the features: the page of the face has a table of them (the owner,
// 22.12.2026).
export function faceOptions(still: boolean): FaceOptions {
  return {
    style: "line",
    variant: "clean",
    look: { gender: "male", age: "adult", seed: 7 },
    mapping,
    tooltips: false,
    life: true,
    transitionMs: still ? 0 : 900,
    label: `Лицо Чернова: ${caption}. Черты лица показывают состояние доски и качества`,
  };
}

// The metrics the face can use: a number not loaded yet moves nothing (it
// would read as zero), so it is left out and the feature keeps its place.
export function known(metrics: readonly Metric[]): MetricInput[] {
  return metrics.filter((m) => m.value !== null).map((m) => ({ code: m.code, label: m.label, value: m.value as number, level: m.level }));
}

export const levelNames: Record<Level, string> = { ok: "норма", warn: "внимание", crit: "плохо" };

// Where «норма» ends, in words: the thresholds of «внимание» and «плохо»
// (the server turns the level at the threshold itself). Empty without them.
export function thresholds(m: Metric | undefined): string {
  if (!m || m.warn === undefined || m.crit === undefined) return "";
  const sign = m.lower_is_worse ? "≤" : "≥";
  const n = (v: number) => v.toLocaleString("ru-RU");
  return `внимание ${sign} ${n(m.warn)}, плохо ${sign} ${n(m.crit)}`;
}

// One row of the table on the page of the face: the feature in words, its
// number, the value now, the level and the thresholds; "—" where there is none.
export interface Row {
  key: string;
  meaning: string;
  label: string;
  value: string;
  level: Level | undefined;
  levelName: string;
  limits: string;
  // The hint over the level dot: the level and where it turns.
  hint: string;
}

export function tableRows(metrics: readonly Metric[]): Row[] {
  const byCode = new Map(metrics.map((m) => [m.code, m]));
  return Object.entries(mapping).map(([key, rule]) => {
    const m = byCode.get(rule.metric);
    return {
      key,
      meaning: meanings[key] ?? key,
      label: m?.label ?? rule.metric,
      value: m?.value === null || m?.value === undefined ? "—" : String(m.value),
      level: m?.level,
      levelName: m?.level ? levelNames[m.level] : "—",
      limits: thresholds(m) || "—",
      hint: m?.level ? [levelNames[m.level], thresholds(m)].filter(Boolean).join(": ") : "",
    };
  });
}
