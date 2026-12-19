import type { Progress, Ref, Snapshot } from "./types";

export type PriorityKey = "urgent" | "high" | "medium" | "low";

export interface PriorityInfo {
  key: PriorityKey;
  label: string;
}

const priorities: Record<string, PriorityInfo> = {
  Urgent: { key: "urgent", label: "срочный" },
  High: { key: "high", label: "высокий" },
  Medium: { key: "medium", label: "средний" },
  Low: { key: "low", label: "низкий" },
};

// An unknown value of the organization field reads as Medium, like a card
// without a priority (the default of the board).
export function priorityInfo(value: string): PriorityInfo {
  return priorities[value] ?? { key: "medium", label: "средний" };
}

// "#3287" for the main repository, "datus#250" for another one.
export function issueRef(ref: Ref): string {
  return `${ref.repo ?? ""}#${ref.number}`;
}

// Share of closed sub-issues, 0..100.
export function progressPercent(p: Progress): number {
  if (p.total <= 0) return 0;
  return Math.min(100, Math.max(0, Math.round((p.done / p.total) * 100)));
}

// Accent of a column, by board status; unknown statuses are grey.
const accents: Record<string, string> = {
  Todo: "#8c959f",
  Ready: "#2b7bd1",
  Pickup: "#8250df",
  "In progress": "#c08a00",
  "Ready to deploy": "#e16f24",
  Done: "#1a7f37",
};

export function columnAccent(status: string): string {
  return accents[status] ?? "#8c959f";
}

// 1539 -> "1 539" with a narrow no-break space, as Russian typography wants.
export function formatCount(n: number): string {
  return new Intl.NumberFormat("ru-RU").format(n).replace(/\s/g, " ");
}

// The board is stale when the last good load is older than this.
export const staleAfterMs = 5 * 60 * 1000;

export function isStale(loadedAt: string, now: Date): boolean {
  const t = Date.parse(loadedAt);
  return Number.isNaN(t) || now.getTime() - t > staleAfterMs;
}

export function formatTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return new Intl.DateTimeFormat("ru-RU", { hour: "2-digit", minute: "2-digit" }).format(d);
}

// A new answer replaces the shown board only when something changed: the
// version (content) or the load time (freshness).
export function isNewer(shown: Snapshot | null, next: Snapshot): boolean {
  return shown === null || shown.version !== next.version || shown.loaded_at !== next.loaded_at;
}

const hexColor = /^#[0-9a-fA-F]{6}$/;

// A label color from the server, or a neutral one if it is not #rrggbb: the
// value goes into style properties.
export function safeColor(color: string): string {
  return hexColor.test(color) ? color : "#5d6b78";
}

// Background of a label chip: its color, faint.
export function chipBackground(color: string): string {
  return hexColor.test(color) ? `${color}1f` : "transparent";
}

// Border of a label chip: its color, half transparent.
export function chipBorder(color: string): string {
  return `${safeColor(color)}59`;
}

// First letter of a team member's name for the round mark on a card.
export function initial(name: string): string {
  return Array.from(name.trim())[0]?.toUpperCase() ?? "";
}
