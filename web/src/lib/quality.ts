// The quality page: types of <base>/api/quality and pure helpers.

import { base as basePath } from "./base";

export interface QualityComponent {
  code: string;
  title: string;
  weight: number;
  raw: number | null;
  counted: number;
  score: number | null;
  failed?: boolean;
}

export interface Block {
  stand: string;
  version: string;
  marks_rules: string;
  computed: string;
  from: string;
  to: string;
  days: number;
  index: number | null;
  ci_low?: number;
  ci_high?: number;
  not_computed?: string;
  sagas: number;
  components: QualityComponent[];
}

// A past window and its index.
export interface Window {
  from: string;
  to: string;
  version: string;
  index: number | null;
}

export interface Latest {
  block: Block;
  previous?: Window;
  delta?: number;
}

export interface Point {
  from: string;
  to: string;
  version: string;
  index: number;
  ci_low?: number;
  ci_high?: number;
  scores: (number | null)[];
  // A point of the daily series from Prometheus (mapus#3303); the others
  // are the reports.
  daily?: boolean;
}

export interface QualitySnapshot {
  version: number;
  loaded_at: string;
  latest: Latest | null;
  series: Point[];
}

const months = [
  "января",
  "февраля",
  "марта",
  "апреля",
  "мая",
  "июня",
  "июля",
  "августа",
  "сентября",
  "октября",
  "ноября",
  "декабря",
];
const monthsShort = ["янв", "фев", "мар", "апр", "мая", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"];

// "2026-12-18" -> a UTC date; the report days are calendar days.
export function parseDay(day: string): Date {
  return new Date(`${day}T00:00:00Z`);
}

function dayBefore(day: string): Date {
  const d = parseDay(day);
  d.setUTCDate(d.getUTCDate() - 1);
  return d;
}

// The window [from, to) in words, its last day included: "4–17 декабря",
// "27 ноября – 10 декабря", "20 декабря 2026 – 2 января 2027".
export function windowLabel(from: string, to: string): string {
  const a = parseDay(from);
  const b = dayBefore(to);
  const am = a.getUTCMonth();
  const bm = b.getUTCMonth();
  if (a.getUTCFullYear() !== b.getUTCFullYear()) {
    return `${a.getUTCDate()} ${months[am]} ${a.getUTCFullYear()} – ${b.getUTCDate()} ${months[bm]} ${b.getUTCFullYear()}`;
  }
  if (am === bm) return `${a.getUTCDate()}–${b.getUTCDate()} ${months[bm]}`;
  return `${a.getUTCDate()} ${months[am]} – ${b.getUTCDate()} ${months[bm]}`;
}

// "2026-12-18" -> "18 декабря".
export function dayLabel(day: string): string {
  const d = parseDay(day);
  return `${d.getUTCDate()} ${months[d.getUTCMonth()]}`;
}

// The last day of a window, short, for an axis: "17 дек".
export function axisLabel(to: string): string {
  const d = dayBefore(to);
  return `${d.getUTCDate()} ${monthsShort[d.getUTCMonth()]}`;
}

// 0.828 -> "0,828", 91 -> "91"; "—" for no value.
export function formatDecimal(v: number | null | undefined, digits = 3): string {
  if (v === null || v === undefined) return "—";
  return new Intl.NumberFormat("ru-RU", { maximumFractionDigits: digits }).format(v);
}

// "+3", "−2" (a real minus), "0".
export function formatDelta(d: number): string {
  if (d > 0) return `+${d}`;
  if (d < 0) return `−${-d}`;
  return "0";
}

// A y range in whole steps around the values with a margin, inside
// [floor, ceil]: [62, 77] with step 5 -> [55, 80].
export function niceRange(values: number[], step: number, floor: number, ceil: number): [number, number] {
  if (values.length === 0) return [floor, ceil];
  let lo = Math.floor((Math.min(...values) - step / 2) / step) * step;
  let hi = Math.ceil((Math.max(...values) + step / 2) / step) * step;
  lo = Math.max(floor, lo);
  hi = Math.min(ceil, hi);
  if (hi <= lo) hi = Math.min(ceil, lo + step);
  return [lo, hi];
}

export function ticks(lo: number, hi: number, step: number): number[] {
  const out: number[] = [];
  for (let v = lo; v <= hi + 1e-9; v += step) out.push(Math.round(v * 1000) / 1000);
  return out;
}

// Runs of neighbouring points of one methodology version: a line never
// joins two versions, their scales differ.
export function versionRuns<T extends { version: string }>(points: T[]): T[][] {
  const runs: T[][] = [];
  for (const p of points) {
    const last = runs[runs.length - 1];
    if (last && last[last.length - 1]?.version === p.version) last.push(p);
    else runs.push([p]);
  }
  return runs;
}

// Axis labels that do not collide: from the last point back, a point gets a
// label when it stands at least minGap px left of the last labelled one. The
// points are on a time scale, so the daily ones crowd where the weekly ones
// do not (mapus#3303): thinning by count would overlap them.
export function spacedLabels(xs: number[], minGap: number): number[] {
  const out: number[] = [];
  let lastX = Infinity;
  for (let i = xs.length - 1; i >= 0; i--) {
    const x = xs[i] ?? 0;
    if (lastX - x >= minGap) {
      out.unshift(i);
      lastX = x;
    }
  }
  return out;
}

// The index of the point nearest to x among xs (sorted ascending).
export function nearest(xs: number[], x: number): number {
  let best = 0;
  for (let i = 1; i < xs.length; i++) {
    if (Math.abs((xs[i] ?? 0) - x) < Math.abs((xs[best] ?? 0) - x)) best = i;
  }
  return best;
}

// The page under the base path: the board, the quality or the face.
export type Route = "board" | "quality" | "face";

export function route(pathname: string, base = basePath): Route {
  const rest = pathname.startsWith(base) ? pathname.slice(base.length) : pathname;
  if (rest === "/quality") return "quality";
  return rest === "/face" ? "face" : "board";
}
