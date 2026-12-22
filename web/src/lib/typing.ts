// The typing line under «Задачи»: new tasks are typed there, a person's way,
// before their cards take a place in the columns (plan decision 15).
//
// The plan of keystrokes is a pure function of (text, random source), carried
// over from the Mapus landing (static/js/gate_typing.js, planPrompt) with its
// pace, slips and corrections; the component only replays it.

import { issueRef } from "./board";
import type { Card, Column, Snapshot } from "./types";

// --- which cards are new -----------------------------------------------------

// Cards of `next` that the shown board did not have, in board order (column
// by column, top to bottom). The first load types nothing: only what came
// after it is new.
export function newCards(shown: Snapshot | null, next: Snapshot): Card[] {
  if (shown === null) return [];
  const known = new Set<string>();
  for (const column of shown.columns) for (const card of column.cards) known.add(card.id);
  const fresh: Card[] = [];
  for (const column of next.columns) for (const card of column.cards) if (!known.has(card.id)) fresh.push(card);
  return fresh;
}

// A column without the cards whose lines are still being typed; its count
// waits with them. With nothing waiting it is the column of the snapshot
// itself, so the board after typing is the board the server sent.
export function withoutPending(column: Column, waiting: ReadonlySet<string>): Column {
  if (waiting.size === 0) return column;
  const cards = column.cards.filter((card) => !waiting.has(card.id));
  if (cards.length === column.cards.length) return column;
  return { ...column, cards, count: column.count - (column.cards.length - cards.length) };
}

// Only what arrives while the page is watched is typed (the owner,
// 21.12.2026): the line opens empty, and what happened while nobody watched —
// a hidden tab, a page back from the history, a stream that dropped and
// replays the missed changes — takes its place on the board at once, without
// a line. After the page comes back into view or the stream (re)opens, the
// boards of the first catchUpMs are that catch-up.
export const catchUpMs = 3000;

export function watching(hidden: boolean, now: number, quietUntil: number): boolean {
  return !hidden && now >= quietUntil;
}

// What is typed for a card: «#N заголовок», or «#N Задача скрыта» for a card
// the service hid (taskus:hidden). Cards labelled private or finance never
// reach the page, so they are never typed.
export function lineText(card: Card): string {
  const title = card.hidden || !card.title ? "Задача скрыта" : card.title.trim();
  return `${issueRef(card)} ${title}`;
}

// --- how a person types it ----------------------------------------------------

// Chance of a slip per character at the reference pace: often enough to be
// noticed, rare enough to stay believable.
export const typoRate = 0.008;

// Milliseconds per character. The range is the effect: a fixed pace is what
// most makes typing look generated. The reference is the pace typoRate is
// quoted at; the three move together (gate_typing.js explains why).
export const paceMin = 45;
export const paceMax = 113;
export const paceReference = 75;

// How many characters may go by before the eye catches the slip.
export const noticeMaxChars = 8;

// Keyboard neighbours, the row above and below included: a slip is a hand
// landing a few millimetres off.
const layouts = [
  ["йцукенгшщзхъ", "фывапролджэ", "ячсмитьбю"],
  ["qwertyuiop", "asdfghjkl", "zxcvbnm"],
];

export function neighbours(ch: string): string[] {
  const lower = ch.toLowerCase();
  const out: string[] = [];
  for (const rows of layouts) {
    rows.forEach((keys, r) => {
      const i = keys.indexOf(lower);
      if (i === -1) return;
      for (const dr of [-1, 0, 1]) {
        const row = rows[r + dr];
        if (!row) continue;
        for (const di of dr === 0 ? [-1, 1] : [-1, 0]) {
          const key = row[i + di];
          if (key) out.push(key);
        }
      }
    });
  }
  return out;
}

export function mistypeOf(ch: string, random: () => number): string | null {
  const options = neighbours(ch);
  if (options.length === 0) return null;
  const wrong = options[Math.floor(random() * options.length)] ?? options[0]!;
  return ch === ch.toLowerCase() ? wrong : wrong.toUpperCase();
}

// A keystroke: a character added, or one erased; `delay` is the pause after it.
export type Step = { ch: string; delay: number } | { back: true; delay: number };

export interface Plan {
  steps: Step[];
  pace: number;
  typoChance: number;
}

// The keystrokes for one line. Replaying them always ends at the text
// exactly: every slip is walked back before typing resumes.
export function planLine(text: string, random: () => number): Plan {
  const steps: Step[] = [];
  if (!text) return { steps, pace: paceReference, typoChance: 0 };

  // One pace per line, the way a person settles into a sentence; a faster
  // hand misses more.
  const pace = paceMin + random() * (paceMax - paceMin);
  const typoChance = Math.min(0.02, typoRate * (paceReference / pace));

  const keyDelay = () => pace * (0.65 + random() * 0.9);
  const pauseAfter = (ch: string) => {
    if (/[.,!?;:]/.test(ch)) return pace * (2.4 + random() * 4);
    if (ch === " " && random() < 0.16) return pace * (1.6 + random() * 3);
    return 0;
  };

  const chars = [...text];
  // Indices below stay inside the text (carry is cut to what is left).
  const at = (k: number) => chars[k] ?? "";
  let i = 0;
  while (i < chars.length) {
    const ch = at(i);
    if (i > 1 && random() < typoChance) {
      const wrong = mistypeOf(ch, random);
      if (wrong) {
        steps.push({ ch: wrong, delay: keyDelay() });
        // Typing carries on over the wrong key for a few characters…
        const carry = Math.min(Math.floor(random() * (noticeMaxChars + 1)), chars.length - i - 1);
        for (let k = 1; k <= carry; k++) steps.push({ ch: at(i + k), delay: keyDelay() });
        // …the hand stops, erases back to the slip (faster than typing) and
        // types the same characters again, correctly.
        steps.push({ back: true, delay: pace * (2.2 + random() * 3.5) });
        for (let k = 0; k < carry; k++) steps.push({ back: true, delay: pace * (0.4 + random() * 0.35) });
        steps.push({ ch, delay: pace * (1.4 + random() * 1.6) });
        for (let k = 1; k <= carry; k++) steps.push({ ch: at(i + k), delay: keyDelay() });
        i += carry + 1;
        continue;
      }
    }
    steps.push({ ch, delay: keyDelay() + pauseAfter(ch) });
    i++;
  }
  return { steps, pace, typoChance };
}

// The text after replaying steps (a step erases one whole character, so a
// letter outside the basic plane is never split).
export function replay(steps: Step[]): string {
  const out: string[] = [];
  for (const step of steps) {
    if ("back" in step) out.pop();
    else out.push(step.ch);
  }
  return out.join("");
}

// --- many at once ------------------------------------------------------------

// The more lines wait, the faster each is typed: a mass move of seven cards
// should not take half a minute. 1 for a single line, up to 4.
export function speedup(waiting: number): number {
  return Math.min(4, 1 + 0.5 * Math.max(0, waiting - 1));
}

// Lines beyond this many in the queue are put down whole, at once: typing a
// hundred titles one by one would keep their cards off the board for minutes.
export const maxTyped = 10;

// How many of `waiting` lines are put down whole before the next is typed.
export function putWhole(waiting: number): number {
  return Math.max(0, waiting - maxTyped);
}

// Typed lines kept above the live one; older are clipped by the window anyway.
export const keepSent = 4;

// The caret shows only around a line (the owner, 22.12.2026): it comes this
// long before the first key and goes when the last key is down, so an idle
// line is empty.
export const caretLeadMs = 500;

// Pauses around a line at normal speed: before it goes up, and before the next.
export const holdMs = [700, 1200] as const;
export const betweenMs = 2400;
