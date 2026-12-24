import { afterEach, describe, expect, it, vi } from "vitest";
import {
  catchingUp,
  catchUp,
  currentPace,
  flightMs,
  flightStyle,
  instant,
  nearView,
  receive,
  setPace,
  shift,
  shiftMs,
} from "./motion";

describe("flightMs", () => {
  it("grows with the distance between 350 and 900 ms", () => {
    expect(flightMs(0)).toBe(350);
    expect(flightMs(400)).toBe(560);
    expect(flightMs(1000)).toBe(885);
    expect(flightMs(5000)).toBe(900);
    expect(flightMs(-5)).toBe(350);
  });
});

describe("shiftMs", () => {
  it("keeps a neighbour's step between 250 and 600 ms", () => {
    expect(shiftMs(0)).toBe(250);
    expect(shiftMs(400)).toBe(400);
    expect(shiftMs(10000)).toBe(600);
  });
});

describe("flightStyle", () => {
  it("starts at the old place and ends at the new one, on top", () => {
    expect(flightStyle(-300, 120, 1)).toContain("translate(-300px, 120px)");
    expect(flightStyle(-300, 120, 0)).toContain("translate(0px, 0px)");
    expect(flightStyle(-300, 120, 0.5)).toContain("translate(-150px, 60px)");
    expect(flightStyle(1, 1, 1)).toContain("z-index: 2");
    expect(flightStyle(1, 1, 1)).toContain("background: var(--bg)");
  });
  it("never scales the card", () => {
    expect(flightStyle(-300, 120, 0.3)).not.toContain("scale");
  });
});

describe("nearView", () => {
  const view = { width: 1440, height: 900 };
  const box = (top: number, left = 56) => ({ top, bottom: top + 120, left, right: left + 190 });
  it("takes what is on screen or just around it", () => {
    expect(nearView(box(300), view)).toBe(true);
    expect(nearView(box(-250), view)).toBe(true);
    expect(nearView(box(1050), view)).toBe(true);
  });
  it("leaves the far end of a long column and a column scrolled away", () => {
    expect(nearView(box(5000), view)).toBe(false);
    expect(nearView(box(-1000), view)).toBe(false);
    expect(nearView(box(300, 2000), view)).toBe(false);
  });
});

describe("setPace", () => {
  it("never slows motion below its own pace", () => {
    setPace(0.5);
    expect(currentPace()).toBe(1);
    setPace(3);
    expect(currentPace()).toBe(3);
    setPace(1);
  });
});

// A page opened again shows the present state at once: nothing it missed is
// played back (the owner, 24.12.2026).
describe("catchUp", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("lasts as long as it was asked to and is never cut short", () => {
    const t = Date.now() + 1_000_000;
    catchUp(3000, t);
    catchUp(10, t);
    expect(catchingUp(t + 2999)).toBe(true);
    expect(catchingUp(t + 3000)).toBe(false);
    expect(instant(t + 2999)).toBe(true);
    expect(instant(t + 3000)).toBe(false);
  });

  it("stops flights, fades and shifts, and gives them back after", () => {
    vi.useFakeTimers();
    vi.setSystemTime(Date.now() + 10_000_000);
    vi.stubGlobal("innerWidth", 1440);
    vi.stubGlobal("innerHeight", 900);
    vi.stubGlobal("getComputedStyle", () => ({ transform: "none", transformOrigin: "0 0" }));
    const node = { isConnected: true, clientWidth: 190, clientHeight: 120, currentCSSZoom: 1 } as unknown as Element;
    const rect = (top: number) =>
      ({ top, left: 56, bottom: top + 120, right: 246, width: 190, height: 120 }) as unknown as DOMRect;
    const rects = { from: rect(300), to: rect(420) };
    const fadeIn = () => receive(node, { key: "card" })().duration;

    catchUp(3000);
    expect(shift(node, rects).duration).toBe(0);
    expect(fadeIn()).toBe(0);
    vi.advanceTimersByTime(3000);
    expect(shift(node, rects).duration).not.toBe(0);
    expect(fadeIn()).toBeGreaterThan(0);
  });
});
