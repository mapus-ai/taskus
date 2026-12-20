// Following a move (step 5, #3291): when a card is about to land out of
// sight, the board first scrolls smoothly to the landing spot, then the card
// flies. In «Лист» the page scrolls (wide screens) and the columns scroll
// sideways in a strip (narrow ones), so "the column scrolls to the target"
// is the page or the strip.
//
// The view follows only a visitor who is watching, not one who is reading:
// after any touch of the page (scroll, click, keys) nothing moves it for
// idleMs. A hidden tab and less motion never follow either.

import type { Snapshot } from "./types";

export const idleMs = 15_000;

// How long the smooth scroll is given before the board changes.
export const settleMs = 600;

// The view follows a card only this many screens away: farther, a smooth
// scroll turns into a whip (the end of «Недавно закрыто» is ~25 000 px down),
// and the card simply flies out of sight.
export const followScreens = 1.5;

export function withinReach(delta: number, size: number): boolean {
  return Math.abs(delta) <= size * followScreens;
}

export interface Move {
  id: string;
  to: string;
  index: number;
}

// Cards that are on both boards in different columns, in the order of `next`.
export function moves(shown: Snapshot, next: Snapshot): Move[] {
  const was = new Map<string, string>();
  for (const column of shown.columns) for (const card of column.cards) was.set(card.id, column.status);
  const out: Move[] = [];
  for (const column of next.columns) {
    column.cards.forEach((card, index) => {
      const from = was.get(card.id);
      if (from !== undefined && from !== column.status) out.push({ id: card.id, to: column.status, index });
    });
  }
  return out;
}

// A card that is in the target column on both boards and stands right by the
// landing spot: the moved card lands just above it (`above`), or, when none
// stays below, just under the nearest one above. Null for a column that has
// no such card (then the column itself is the target).
export function landingNeighbour(
  shown: Snapshot,
  next: Snapshot,
  move: Move,
): { id: string; above: boolean } | null {
  const target = next.columns.find((c) => c.status === move.to);
  const before = shown.columns.find((c) => c.status === move.to);
  if (!target || !before) return null;
  const stays = new Set(before.cards.map((c) => c.id));
  for (let i = move.index + 1; i < target.cards.length; i++) {
    const id = target.cards[i]?.id;
    if (id !== undefined && stays.has(id)) return { id, above: true };
  }
  for (let i = move.index - 1; i >= 0; i--) {
    const id = target.cards[i]?.id;
    if (id !== undefined && stays.has(id)) return { id, above: false };
  }
  return null;
}

// How far to scroll along one axis so that [start, end] (relative to the
// visible part, which is `size` long) is in view with `margin` to spare:
// 0 when it already is. A span longer than the view shows its start.
export function scrollDelta(start: number, end: number, size: number, margin: number): number {
  if (start >= margin && end <= size - margin) return 0;
  if (start < margin) return start - margin;
  return Math.min(end - (size - margin), start - margin);
}
