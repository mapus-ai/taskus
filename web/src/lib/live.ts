// The stream /events of a page that may stay open for days.
//
// EventSource comes back by itself only from a drop it is told about. A
// computer that slept, a changed network or a tunnel that went away leave a
// connection that looks open and says nothing, for ever: no error comes. So
// the page listens for silence. The server pings every 25 s
// (internal/board/sse.go), a hidden tab hears it too; a stream that has said
// nothing for `aliveMs` is dead and is opened again. A new EventSource sends
// no Last-Event-ID, so the server starts it with a whole snapshot.

import { retryDelay } from "./events";

// The stream is alive while something came within this time: two pings and a
// little more.
export const aliveMs = 60_000;
// Back in view, the page does not wait for the second ping to be missed.
export const backMs = 35_000;
// An attempt without an answer: the server answers at once, 503 included.
export const openMs = 20_000;
// How often the silence is looked at (a hidden tab: once a minute at best,
// browsers slow its timers down).
export const watchMs = 10_000;

// A request must end too: one that hangs on a dead connection would keep the
// page from asking again. Undefined where the browser has no such signal.
export const fetchMs = 20_000;
export function within(ms: number = fetchMs): AbortSignal | undefined {
  return typeof AbortSignal.timeout === "function" ? AbortSignal.timeout(ms) : undefined;
}

export interface Listeners {
  // Named events of the stream with their JSON text; "ping" is counted here.
  events: Record<string, (data: string) => void>;
  // Anything came, before its own listener.
  heard?: () => void;
  // Opened, or opened again: what comes first is the present state.
  opened?: () => void;
  // Dropped, refused or silent: changes may be missed from now on.
  lost?: () => void;
}

export interface Live {
  alive(): boolean;
  // Opens the stream anew, from a whole snapshot: the page lost track. No
  // storm comes of it: a snapshot always fits, only a later change may not.
  restart(): void;
  stop(): void;
}

export function live(url: string, on: Listeners): Live {
  if (typeof EventSource !== "function") return { alive: () => false, restart: () => {}, stop: () => {} };

  let source: EventSource | null = null;
  let retry: ReturnType<typeof setTimeout> | undefined;
  // Attempts in a row that brought nothing.
  let failures = 0;
  // When the stream last said anything; 0 while it is not open.
  let heardAt = 0;
  // The last sign of life of any kind: an attempt, its answer, an error the
  // browser is already retrying after, an event.
  let signAt = 0;
  let answered = false;

  // By the wall clock, which goes on while the computer sleeps; a clock set
  // back counts as silence too.
  const since = (at: number) => Math.abs(Date.now() - at);

  const hear = () => {
    heardAt = signAt = Date.now();
    failures = 0;
    on.heard?.();
  };
  const lose = () => {
    heardAt = 0;
    on.lost?.();
  };
  const drop = () => {
    clearTimeout(retry);
    retry = undefined;
    source?.close();
    source = null;
  };
  const later = () => {
    drop();
    failures += 1;
    retry = setTimeout(open, retryDelay(failures));
  };

  function open(): void {
    drop();
    const own = new EventSource(url);
    source = own;
    signAt = Date.now();
    answered = false;
    own.addEventListener("open", () => {
      signAt = Date.now();
      answered = true;
      on.opened?.();
    });
    own.addEventListener("ping", hear);
    for (const [name, listener] of Object.entries(on.events)) {
      own.addEventListener(name, (e) => {
        hear();
        listener((e as MessageEvent<string>).data);
      });
    }
    // After a drop EventSource comes back by itself; a refusal (429, 503, a
    // proxy without the route) closes it for good: try again a little later,
    // then less often (retryDelay).
    own.onerror = () => {
      if (source !== own) return;
      signAt = Date.now();
      answered = false;
      lose();
      if (own.readyState === EventSource.CLOSED) later();
    };
  }

  // Opens a stream that has been silent for `limit`. One that never said a
  // word is not asked again at once: the reason may be on the way there.
  function watch(limit: number): void {
    if (!source || since(signAt) <= (answered ? limit : openMs)) return;
    const spoke = heardAt > 0;
    lose();
    if (spoke) open();
    else later();
  }

  const timer = setInterval(() => watch(aliveMs), watchMs);
  // In view again, awake or online again: look at once. A page waiting for
  // its next attempt makes it now.
  const back = () => {
    if (document.visibilityState !== "visible") return;
    if (retry !== undefined) open();
    else watch(backMs);
  };
  document.addEventListener("visibilitychange", back);
  document.addEventListener("resume", back);
  addEventListener("pageshow", back);
  addEventListener("online", back);

  open();
  return {
    alive: () => heardAt > 0 && since(heardAt) < aliveMs,
    restart: () => {
      lose();
      open();
    },
    stop: () => {
      clearInterval(timer);
      drop();
      document.removeEventListener("visibilitychange", back);
      document.removeEventListener("resume", back);
      removeEventListener("pageshow", back);
      removeEventListener("online", back);
    },
  };
}
