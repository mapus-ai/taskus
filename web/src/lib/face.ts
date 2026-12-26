// The face of the board (mapus#3416, steps Ш7 and Ш10): a Chernoff face
// (github.com/juks/chernoff-faces) whose features follow the numbers of the
// board, the quality reports and the health of the site. The server counts the state
// (internal/face): the "status" event of /events and GET /api/status; the
// "face.event" events are one-off news the face reacts to briefly.
//
// The style is the owner's choice of 22.12.2026: «Используй на сайте стиль
// man line clean».

import type { FaceEvent as ComponentEvent, FaceOptions, Mapping, MetricInput, Rule } from "chernoff-faces";

export type Level = "ok" | "warn" | "crit";

export interface Metric {
  code: string;
  label: string;
  // null while its source has not loaded or does not answer.
  value: number | null;
  level?: Level;
  source: "board" | "quality" | "site";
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
// (376 open tasks, 142 bugs, 17 in Pickup, 6 waiting for release, index 71;
// about 50 in progress over 20–26.12.2026): a usual day keeps the face calm, and it
// changes visibly well before the levels of the config turn red. Those of the
// site, by 14 days of its access log (config face.levels): the calm end is an
// ordinary day, the other one is «плохо». The scale of the latency was set for
// p95 and kept for p99 by the owner's word (mapus#3737): the face is a little
// wider than ordinary on most days.
export const mapping: Mapping = {
  mood: { metric: "quality_index", domain: [55, 85] },
  tiredness: { metric: "open_tasks", domain: [250, 600], curve: "sqrt" },
  anger: { metric: "in_progress", domain: [40, 120] },
  alarm: [
    { metric: "urgent", domain: [0, 3] },
    { metric: "errors_percent", domain: [0.5, 3] },
  ],
  neglect: { metric: "deploy_hours", domain: [12, 96] },
  // From the ordinary width up. The line style has no blush, and of the other
  // free features (gaze, size of the eyes, width of the mouth) none changes
  // the picture by even a tenth of what the width does.
  face_width: { metric: "page_p99", domain: [0.3, 2], range: [0.5, 1], curve: "sqrt" },
  hair_messy: { metric: "pickup", domain: [0, 60] },
  acne: { metric: "open_bugs", domain: [100, 300], max: 8 },
  // The finished tasks that wait for a release (the owner, 26.12.2026): the
  // mood already follows the index.
  glasses: { metric: "ready_to_deploy", values: { ok: null, warn: "light", crit: "dark" } },
};

// What each expression means on the page of the face, in words.
export const meanings: Record<string, string> = {
  mood: "Настроение: ниже индекс — грустнее",
  tiredness: "Усталость: тяжёлые веки, мешки под глазами",
  anger: "Хмурится: брови сведены",
  alarm: "Тревога: брови вверх, рот открыт",
  neglect: "Запущенность: отрастают волосы и борода",
  face_width: "Ширина лица",
  hair_messy: "Растрёпанные волосы",
  acne: "Прыщи",
  glasses: "Очки: с диоптриями, чтобы всмотреться, тёмные, если «всё плохо»",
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
    label: `Лицо Чернова: ${caption}. Черты лица показывают состояние доски, качества и сайта`,
  };
}

// The rules of the mapping, one per metric of a feature.
function rules(): [string, Rule][] {
  return Object.entries(mapping).flatMap(([key, given]) => [given].flat().map((rule): [string, Rule] => [key, rule]));
}

export const mapped: ReadonlySet<string> = new Set(rules().map(([, rule]) => rule.metric));

// What the face is silent about: the names of its numbers without a value,
// as a part of a sentence («ошибки сайта», without the unit).
// The face holds what it knew of them, and so it may look calm for nothing:
// the page fades it and says what is missing.
export function missing(metrics: readonly Metric[]): string[] {
  return metrics.filter((m) => m.value === null && mapped.has(m.code)).map((m) => m.label[0]!.toLowerCase() + m.label.slice(1).replace(/, \S+$/, ""));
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

export const noData = "нет данных";

export function number(m: Metric | undefined): string {
  return m?.value === null || m?.value === undefined ? noData : m.value.toLocaleString("ru-RU");
}

// One row of the table on the page of the face: the feature in words, its
// number, the value now, the level and the thresholds; "—" where there is none.
// A feature that follows two numbers has two rows.
export interface Row {
  key: string;
  // The number of the row.
  code: string;
  meaning: string;
  label: string;
  value: string;
  level: Level | undefined;
  levelName: string;
  limits: string;
  // The hint over the level dot: the level and where it turns.
  hint: string;
}

// The table by kinds of numbers, in this order (the owner, 26.12.2026,
// mapus#3737). The hours since the release stand with the tasks: a release is
// what the finished ones wait for. A test holds every mapped number in a group.
const kinds: { title: string; codes: string[] }[] = [
  { title: "Индекс качества", codes: ["quality_index"] },
  { title: "Задачи", codes: ["open_tasks", "open_bugs", "urgent", "in_progress", "pickup", "ready_to_deploy", "deploy_hours"] },
  { title: "Ошибки и задержки", codes: ["errors_percent", "page_p99"] },
];

export interface Group {
  title: string;
  rows: Row[];
}

export function tableGroups(metrics: readonly Metric[]): Group[] {
  const rows = tableRows(metrics);
  return kinds.map(({ title, codes }) => ({ title, rows: codes.flatMap((code) => rows.filter((r) => r.code === code)) }));
}

export function tableRows(metrics: readonly Metric[]): Row[] {
  const byCode = new Map(metrics.map((m) => [m.code, m]));
  return rules().map(([key, rule]) => {
    const m = byCode.get(rule.metric);
    return {
      code: rule.metric,
      key: `${key}:${rule.metric}`,
      meaning: meanings[key] ?? key,
      label: m?.label ?? rule.metric,
      value: number(m),
      level: m?.level,
      levelName: m?.level ? levelNames[m.level] : "—",
      limits: thresholds(m) || "—",
      hint: m?.level ? [levelNames[m.level], thresholds(m)].filter(Boolean).join(": ") : m?.value === null ? noData : "",
    };
  });
}
