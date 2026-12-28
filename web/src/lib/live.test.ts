import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { aliveMs, backMs, live, openMs, watchMs, within, type Listeners } from "./live";

// EventSource by hand: the test says what comes and when.
class FakeSource extends EventTarget {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  static all: FakeSource[] = [];
  readyState = 0;
  onerror: (() => void) | null = null;
  constructor(readonly url: string) {
    super();
    FakeSource.all.push(this);
  }
  close(): void {
    this.readyState = 2;
  }
  // A closed source says nothing more, as in a browser.
  answer(): void {
    if (this.readyState === 2) return;
    this.readyState = 1;
    this.dispatchEvent(new Event("open"));
  }
  say(name: string, data = "{}"): void {
    if (this.readyState === 2) return;
    this.dispatchEvent(new MessageEvent(name, { data }));
  }
  fail(readyState: number): void {
    if (this.readyState === 2) return;
    this.readyState = readyState;
    this.onerror?.();
  }
}

const last = () => FakeSource.all.at(-1)!;
const opened = () => FakeSource.all.length;
const openNow = () => FakeSource.all.filter((s) => s.readyState !== FakeSource.CLOSED).length;

let page: EventTarget & { visibilityState: string };
let view: EventTarget;
let calls: string[];
let on: Listeners;

function see(state: "visible" | "hidden"): void {
  page.visibilityState = state;
  page.dispatchEvent(new Event("visibilitychange"));
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-12-28T18:00:00Z"));
  FakeSource.all = [];
  page = Object.assign(new EventTarget(), { visibilityState: "visible" });
  view = new EventTarget();
  vi.stubGlobal("EventSource", FakeSource);
  vi.stubGlobal("document", page);
  vi.stubGlobal("addEventListener", view.addEventListener.bind(view));
  vi.stubGlobal("removeEventListener", view.removeEventListener.bind(view));
  calls = [];
  on = {
    heard: () => calls.push("heard"),
    opened: () => calls.push("opened"),
    lost: () => calls.push("lost"),
    events: { status: (data) => calls.push(`status ${data}`) },
  };
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("live", () => {
  it("hands the events over and is alive while something comes", () => {
    const stream = live("/events", on);
    expect(last().url).toBe("/events");
    expect(stream.alive()).toBe(false);
    last().answer();
    last().say("status", "1");
    expect(calls).toEqual(["opened", "heard", "status 1"]);
    expect(stream.alive()).toBe(true);
    stream.stop();
  });

  it("keeps a stream that only pings, however long", () => {
    const stream = live("/events", on);
    last().answer();
    for (let i = 0; i < 400; i++) {
      vi.advanceTimersByTime(25_000);
      last().say("ping");
    }
    expect(opened()).toBe(1);
    expect(stream.alive()).toBe(true);
    stream.stop();
  });

  it("opens a silent stream again, in a hidden tab too", () => {
    const stream = live("/events", on);
    last().answer();
    last().say("ping");
    see("hidden");
    const dead = last();
    vi.advanceTimersByTime(aliveMs);
    expect(opened()).toBe(1);
    vi.advanceTimersByTime(watchMs);
    expect(opened()).toBe(2);
    expect(dead.readyState).toBe(FakeSource.CLOSED);
    expect(calls.at(-1)).toBe("lost");
    expect(stream.alive()).toBe(false);
    last().answer();
    last().say("status", "2");
    expect(calls.at(-1)).toBe("status 2");
    expect(stream.alive()).toBe(true);
    stream.stop();
  });

  it("sees that the computer slept at the first tick after it", () => {
    const stream = live("/events", on);
    last().answer();
    last().say("ping");
    // Timers stand still while it sleeps, the clock does not.
    vi.setSystemTime(Date.now() + 8 * 3_600_000);
    expect(stream.alive()).toBe(false);
    vi.advanceTimersByTime(watchMs);
    expect(opened()).toBe(2);
    stream.stop();
  });

  it("takes a clock set back for silence, not for a long life", () => {
    const stream = live("/events", on);
    last().answer();
    last().say("ping");
    vi.setSystemTime(Date.now() - 3_600_000);
    expect(stream.alive()).toBe(false);
    vi.advanceTimersByTime(watchMs);
    expect(opened()).toBe(2);
    stream.stop();
  });

  it("looks at once when the tab is back in view", () => {
    const stream = live("/events", on);
    last().answer();
    last().say("ping");
    see("hidden");
    vi.setSystemTime(Date.now() + backMs + 1);
    see("visible");
    expect(opened()).toBe(2);
    // A stream heard a moment ago stays.
    last().answer();
    last().say("ping");
    see("hidden");
    see("visible");
    expect(opened()).toBe(2);
    stream.stop();
  });

  it.each(["resume", "pageshow", "online"])("looks at once on %s", (name) => {
    const stream = live("/events", on);
    last().answer();
    last().say("ping");
    vi.setSystemTime(Date.now() + backMs + 1);
    (name === "resume" ? page : view).dispatchEvent(new Event(name));
    expect(opened()).toBe(2);
    stream.stop();
  });

  it("leaves a dropped stream to the browser, unless its attempt hangs", () => {
    const stream = live("/events", on);
    last().answer();
    last().say("ping");
    last().fail(FakeSource.CONNECTING);
    expect(calls.at(-1)).toBe("lost");
    expect(stream.alive()).toBe(false);
    // The browser tries on: every failure is a sign of life.
    for (let i = 0; i < 20; i++) {
      vi.advanceTimersByTime(6_000);
      last().fail(FakeSource.CONNECTING);
    }
    expect(opened()).toBe(1);
    vi.advanceTimersByTime(openMs + watchMs);
    expect(last().readyState).toBe(FakeSource.CLOSED);
    vi.advanceTimersByTime(6_000);
    expect(opened()).toBe(2);
    stream.stop();
  });

  it("asks a refused stream again, less and less often, and at once in view", () => {
    const stream = live("/events", on);
    last().fail(FakeSource.CLOSED);
    vi.advanceTimersByTime(4_000);
    expect(opened()).toBe(1);
    vi.advanceTimersByTime(2_000);
    expect(opened()).toBe(2);
    last().fail(FakeSource.CLOSED);
    vi.advanceTimersByTime(8_000);
    expect(opened()).toBe(2);
    see("visible");
    expect(opened()).toBe(3);
    // The attempt that waited is not made on top of it.
    vi.advanceTimersByTime(8_000);
    expect(opened()).toBe(3);
    stream.stop();
  });

  it("never holds two streams, and none after stop", () => {
    const stream = live("/events", on);
    for (let i = 0; i < 30; i++) {
      if (i % 3 === 0) last().answer();
      if (i % 3 === 0) last().say("ping");
      if (i % 5 === 0) last().fail(FakeSource.CLOSED);
      vi.advanceTimersByTime(45_000);
      see(i % 2 ? "visible" : "hidden");
      expect(openNow()).toBeLessThanOrEqual(1);
    }
    stream.stop();
    const n = opened();
    expect(openNow()).toBe(0);
    vi.advanceTimersByTime(600_000);
    see("visible");
    view.dispatchEvent(new Event("online"));
    expect(opened()).toBe(n);
  });

  it("restarts from a new source at once", () => {
    const stream = live("/events", on);
    last().answer();
    last().say("ping");
    const old = last();
    stream.restart();
    expect(opened()).toBe(2);
    expect(old.readyState).toBe(FakeSource.CLOSED);
    expect(calls.at(-1)).toBe("lost");
    stream.stop();
  });

  it("does nothing where there is no EventSource", () => {
    vi.stubGlobal("EventSource", undefined);
    const stream = live("/events", on);
    expect(stream.alive()).toBe(false);
    stream.restart();
    stream.stop();
  });
});

describe("within", () => {
  it("ends a request that hangs", () => {
    vi.useRealTimers();
    expect(within(1)).toBeInstanceOf(AbortSignal);
  });

  it("asks without a limit where the browser knows none", () => {
    vi.stubGlobal("AbortSignal", {});
    expect(within()).toBeUndefined();
  });
});
