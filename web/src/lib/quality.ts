// The quality page: types of /workshop/api/quality and pure helpers.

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
  change: string;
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

export interface ReportSummary {
  name: string;
  title: string;
  from: string;
  to: string;
  version: string;
  index: number | null;
  ci_low?: number;
  ci_high?: number;
}

export interface Latest {
  name: string;
  title: string;
  block: Block;
  previous?: ReportSummary;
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
  report?: string;
}

export interface QualitySnapshot {
  version: number;
  loaded_at: string;
  latest: Latest | null;
  reports: ReportSummary[];
  series: Point[];
  skipped?: string[];
}

export interface ReportPage {
  name: string;
  title: string;
  html: string;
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

// The index of the point nearest to x among xs (sorted ascending).
export function nearest(xs: number[], x: number): number {
  let best = 0;
  for (let i = 1; i < xs.length; i++) {
    if (Math.abs((xs[i] ?? 0) - x) < Math.abs((xs[best] ?? 0) - x)) best = i;
  }
  return best;
}

// The page under /workshop: the board, the quality, or one report.
export type Route = { page: "board" } | { page: "quality" } | { page: "report"; name: string };

export function route(pathname: string, base = "/workshop"): Route {
  const rest = pathname.startsWith(base) ? pathname.slice(base.length) : pathname;
  const m = /^\/quality\/([^/]+)$/.exec(rest);
  if (m?.[1]) return { page: "report", name: decodeURIComponent(m[1]) };
  if (rest === "/quality") return { page: "quality" };
  return { page: "board" };
}
