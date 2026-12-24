// How cards move on the board (step 5, #3291). One pair of transitions for all
// columns, keyed by the card id, like Svelte's crossfade:
// - a card that leaves one column and comes to another flies from its old
//   place to the new one, over the others; the copy left behind fades where
//   it stood. Svelte pins the leaving copy (position: absolute) while it
//   fades, so with `animate:flip` on the cards the neighbours close the old
//   place and open the new one smoothly;
// - a card that only comes (a new task, after its line is typed) fades in;
// - a card that only goes (to Archive or Suspended) fades out, and its place
//   closes the same way.
// Stock crossfade scales both copies to each other's size, which stretches
// the text of cards whose titles wrap differently; here nothing is scaled.
// Less motion: everything is instant.

import { flip } from "svelte/animate";
import { cubicOut } from "svelte/easing";
import type { AnimationConfig } from "svelte/animate";
import type { TransitionConfig } from "svelte/transition";

export function lessMotion(): boolean {
  return typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
}

// Until then the page catches up with what it missed: it was hidden, or its
// stream was down (typing.ts, catchUpMs). What comes meanwhile is the present
// state, not news: it is shown at once and never played back (the owner,
// 24.12.2026).
let quietUntil = 0;

export function catchUp(ms: number, now: number = Date.now()): void {
  quietUntil = Math.max(quietUntil, now + ms);
}

export function catchingUp(now: number = Date.now()): boolean {
  return now < quietUntil;
}

// Nobody watches a hidden tab: its changes take their places at once, as
// under less motion (plan, «скрытая вкладка — без анимации, сразу итог») and
// during a catch-up.
export function instant(now: number = Date.now()): boolean {
  return lessMotion() || (typeof document !== "undefined" && document.hidden) || catchingUp(now);
}

// The queue of many moves (queue.ts) plays faster as it grows: every
// duration here is divided by the pace it sets (1 for a single change).
let pace = 1;

export function setPace(value: number): void {
  pace = Math.max(1, value);
}

export function currentPace(): number {
  return pace;
}

// Milliseconds of a flight over `distance` pixels: long flights take longer,
// but none is a crawl.
export function flightMs(distance: number): number {
  return Math.round(Math.min(900, Math.max(350, Math.sqrt(Math.max(0, distance)) * 28)));
}

// Milliseconds for a neighbour to take its new place.
export function shiftMs(distance: number): number {
  return Math.round(Math.min(600, Math.max(250, Math.sqrt(Math.max(0, distance)) * 20)));
}

// A box within `margin` pixels of the viewport: what the eye can follow.
export function nearView(
  box: { top: number; bottom: number; left: number; right: number },
  view: { width: number; height: number },
  margin = 200,
): boolean {
  return box.bottom > -margin && box.top < view.height + margin && box.right > -margin && box.left < view.width + margin;
}

// `animate:shift` on a card: a neighbour slides to its new place. Only cards
// near the screen move — a card leaving the top of a long column shifts two
// hundred others, and animating those nobody sees costs the phone for
// nothing; they take their places at once.
export function shift(node: Element, rects: { from: DOMRect; to: DOMRect }): AnimationConfig {
  const view = { width: innerWidth, height: innerHeight };
  if (instant() || !(nearView(rects.from, view) || nearView(rects.to, view))) return { duration: 0 };
  return flip(node, rects, { duration: (d) => shiftMs(d) / pace, easing: cubicOut });
}

export const fadeInMs = 260;
export const fadeOutMs = 220;

// The style of a flying card at progress t (0 at the old place, 1 at the
// new): translated back by the rest of the way, on top of its neighbours and
// over a background of its own, so the text it passes over does not show.
export function flightStyle(dx: number, dy: number, u: number): string {
  const x = Math.round(u * dx * 10) / 10;
  const y = Math.round(u * dy * 10) / 10;
  return `transform: translate(${x}px, ${y}px); position: relative; z-index: 2; background: var(--bg);`;
}

type Deferred = () => TransitionConfig;
type Pair = (node: Element, params: { key: string }) => Deferred;

function arrive(from: Element, node: Element): TransitionConfig {
  if (instant()) return { duration: 0 };
  const a = from.getBoundingClientRect();
  const b = node.getBoundingClientRect();
  const dx = a.left - b.left;
  const dy = a.top - b.top;
  return {
    duration: flightMs(Math.hypot(dx, dy)) / pace,
    easing: cubicOut,
    css: (_t, u) => flightStyle(dx, dy, u),
  };
}

function fade(ms: number): TransitionConfig {
  if (instant()) return { duration: 0 };
  return { duration: ms / pace, easing: cubicOut, css: (t) => `opacity: ${t};` };
}

function pair(items: Map<string, Element>, counterparts: Map<string, Element>, intro: boolean): Pair {
  return (node, params) => {
    items.set(params.key, node);
    return () => {
      const other = counterparts.get(params.key);
      // An entry left behind (its transition never ran, or it is this very
      // node) is not a pair: only a live other copy is.
      if (other && other !== node && other.isConnected) {
        counterparts.delete(params.key);
        return intro ? arrive(other, node) : fade(fadeOutMs / 2);
      }
      if (other) counterparts.delete(params.key);
      items.delete(params.key);
      return fade(intro ? fadeInMs : fadeOutMs);
    };
  };
}

const leaving = new Map<string, Element>();
const coming = new Map<string, Element>();

// `out:send` on the card in its old column, `in:receive` in the new one.
export const send = pair(leaving, coming, false);
export const receive = pair(coming, leaving, true);
