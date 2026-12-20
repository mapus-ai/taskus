import { describe, expect, it } from "vitest";
import { currentPace, flightMs, flightStyle, nearView, setPace, shiftMs } from "./motion";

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
