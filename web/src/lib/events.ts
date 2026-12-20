// The stream /production/events (step 3, #3289): the server sends a snapshot
// first, then the changes of every new board and a head that closes them
// (internal/board/diff.go). The page plays the changes on the board it got
// last and, at the head, has the next board: the same thing a poll of
// /api/board would give, without the poll.

import type { Card, Column, Counters, Snapshot } from "./types";

export const changeNames = ["card.removed", "card.added", "card.moved", "card.updated"] as const;
export type ChangeName = (typeof changeNames)[number];

export interface Change {
  id?: string;
  card?: Card;
  from?: string;
  to?: string;
  // The card the placed one stands right under; none for the top.
  after?: string;
}

export interface Head {
  version: number;
  loaded_at: string;
  counters: Counters;
  latest?: string;
}

// The columns after one change, or null when the change does not fit them
// (a card that is not there, a column that does not exist): the page then
// reads the whole board again instead of showing a wrong one.
export function applyChange(columns: Column[], name: ChangeName, change: Change): Column[] | null {
  const id = name === "card.removed" ? change.id : change.card?.id;
  if (!id) return null;
  const at = columns.findIndex((c) => c.cards.some((k) => k.id === id));
  const lists = columns.map((c) => c.cards);
  switch (name) {
    case "card.removed":
    case "card.updated": {
      if (at < 0) return null;
      const list = lists[at]!;
      lists[at] =
        name === "card.removed" ? list.filter((k) => k.id !== id) : list.map((k) => (k.id === id ? change.card! : k));
      break;
    }
    case "card.added":
    case "card.moved": {
      if ((name === "card.added") !== (at < 0)) return null;
      const to = columns.findIndex((c) => c.status === change.to);
      if (to < 0) return null;
      if (at >= 0) lists[at] = lists[at]!.filter((k) => k.id !== id);
      const list = lists[to]!;
      let place = 0;
      if (change.after) {
        place = list.findIndex((k) => k.id === change.after) + 1;
        if (place === 0) return null;
      }
      lists[to] = [...list.slice(0, place), change.card!, ...list.slice(place)];
      break;
    }
  }
  return columns.map((c, i) => (lists[i] === c.cards ? c : { ...c, cards: lists[i]!, count: lists[i]!.length }));
}

// The next board: the head of the server over the columns played so far.
export function withHead(base: Snapshot, columns: Column[], head: Head): Snapshot {
  const next: Snapshot = { ...base, ...head, columns };
  if (head.latest === undefined) delete next.latest;
  return next;
}

// The wait before the page opens a refused stream again: 5 s after the first
// refusal (a restart: the service answers 503 until the board loads, ~15 s),
// doubling up to a minute while refusals go on, and a fifth either way so
// that pages refused together do not come back together.
export function retryDelay(failures: number, random: number = Math.random()): number {
  const base = Math.min(5_000 * 2 ** Math.max(0, failures - 1), 60_000);
  return Math.round(base * (0.9 + 0.2 * random));
}
