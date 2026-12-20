// Many changes at once (a night deploy moves 5–10 cards) go through one
// shared queue (plan, «много разом»): the board steps from what is shown to
// the new one a change at a time, faster as the queue grows.
//
// The steps are whole boards, so the page only ever swaps one board for the
// next and the transitions of motion.ts do the rest:
// 1. the cards that left the board fade out, together;
// 2. each card that changed column moves, one per step, in the order of the
//    new board;
// 3. the new board itself: new cards (after their line), order within
//    columns, card details, counters.
// A new board arriving midway replaces the steps left: the queue is rebuilt
// from what is shown to the newest.

import type { Card, Column, Snapshot } from "./types";

// The pause between two steps at pace 1: a flight (≤ 900 ms) ends before the
// next starts.
export const stepMs = 1100;

// The steps from `shown` to `next`, `next` last. A single change is one step.
export function steps(shown: Snapshot, next: Snapshot): Snapshot[] {
  const latest = new Map<string, Card>();
  const target = new Map<string, string>();
  for (const column of next.columns) {
    for (const card of column.cards) {
      latest.set(card.id, card);
      target.set(card.id, column.status);
    }
  }

  let lists = new Map<string, Card[]>(shown.columns.map((c) => [c.status, [...c.cards]]));
  const out: Snapshot[] = [];
  const take = () => out.push(board(next, lists));

  // 1. Cards no longer on the board.
  let gone = false;
  for (const [status, cards] of lists) {
    const kept = cards.filter((card) => target.has(card.id));
    if (kept.length !== cards.length) {
      lists.set(status, kept);
      gone = true;
    }
  }
  if (gone) take();

  // 2. Moves, one per step.
  for (const column of next.columns) {
    for (const card of column.cards) {
      const from = [...lists].find(([, cards]) => cards.some((c) => c.id === card.id))?.[0];
      if (from === undefined || from === column.status) continue;
      lists = new Map(lists);
      lists.set(
        from,
        (lists.get(from) ?? []).filter((c) => c.id !== card.id),
      );
      lists.set(column.status, place(lists.get(column.status) ?? [], column, card));
      take();
    }
  }

  // 3. The new board replaces the last step: it is that step and the rest.
  if (out.length > 0) out.pop();
  out.push(next);
  return out;
}

// `card` put into `list` (the cards the column has now) where the new board
// has it: right after the nearest card above it that is already there, or
// right before the nearest below, or at the end.
function place(list: Card[], column: Column, card: Card): Card[] {
  const index = column.cards.findIndex((c) => c.id === card.id);
  const at = (id: string) => list.findIndex((c) => c.id === id);
  for (let i = index - 1; i >= 0; i--) {
    const k = at(column.cards[i]!.id);
    if (k >= 0) return [...list.slice(0, k + 1), card, ...list.slice(k + 1)];
  }
  for (let i = index + 1; i < column.cards.length; i++) {
    const k = at(column.cards[i]!.id);
    if (k >= 0) return [...list.slice(0, k), card, ...list.slice(k)];
  }
  return [...list, card];
}

// A step: the new board's header (version, time, counters, labels) with the
// columns as they stand. Cards that kept their place show the old details
// until the last step; a moved card flies with its new ones.
function board(next: Snapshot, lists: Map<string, Card[]>): Snapshot {
  return {
    ...next,
    columns: next.columns.map((column) => {
      const cards = lists.get(column.status) ?? [];
      return { ...column, cards, count: cards.length };
    }),
  };
}
