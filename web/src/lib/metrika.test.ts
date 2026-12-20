import { describe, expect, it } from "vitest";
import { COUNTER_ID, INIT_OPTIONS, TAG_URL, startMetrika, type MetrikaEnv } from "./metrika";

function fakeEnv(readyState: DocumentReadyState, withIdle = true) {
  const appended: string[] = [];
  const listeners: Array<() => void> = [];
  const idleCalls: number[] = [];
  const timers: number[] = [];
  const scripts: Array<{ src: string }> = [];
  const document = {
    readyState,
    referrer: "https://mapus.ai/",
    location: { href: "https://mapus.ai/production/quality" },
    scripts,
    head: { appendChild: (el: { src: string }) => { appended.push(el.src); scripts.push(el); } },
    createElement: () => ({ async: false, src: "" }),
  } as unknown as Document;
  const env: MetrikaEnv = {
    document,
    addEventListener: (_type, fn) => listeners.push(fn),
    setTimeout: (fn, ms) => { timers.push(ms); fn(); },
  };
  if (withIdle) env.requestIdleCallback = (fn, opts) => { idleCalls.push(opts.timeout); fn(); };
  return { env, appended, listeners, idleCalls, timers };
}

describe("startMetrika", () => {
  it("queues init with the Mapus options and Webvisor off", () => {
    const { env } = fakeEnv("complete");
    startMetrika(env);
    const calls = env.ym?.a ?? [];
    expect(calls).toHaveLength(1);
    const [id, method, options] = calls[0] as [number, string, Record<string, unknown>];
    expect([id, method]).toEqual([COUNTER_ID, "init"]);
    expect(options).toMatchObject({ ...INIT_OPTIONS, url: "https://mapus.ai/production/quality" });
    expect(options.webvisor).toBe(false);
  });

  it("loads tag.js only after load, when idle, with a 2 s ceiling", () => {
    const { env, appended, listeners, idleCalls } = fakeEnv("loading");
    startMetrika(env);
    expect(appended).toEqual([]);
    expect(listeners).toHaveLength(1);
    listeners[0]?.();
    expect(idleCalls).toEqual([2000]);
    expect(appended).toEqual([TAG_URL]);
  });

  it("falls back to a timer without requestIdleCallback", () => {
    const { env, appended, timers } = fakeEnv("complete", false);
    startMetrika(env);
    expect(timers).toEqual([1200]);
    expect(appended).toEqual([TAG_URL]);
  });

  it("starts once per page", () => {
    const { env, appended } = fakeEnv("complete");
    startMetrika(env);
    startMetrika(env);
    expect(appended).toEqual([TAG_URL]);
    expect(env.ym?.a).toHaveLength(1);
  });
});
