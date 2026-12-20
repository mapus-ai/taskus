<script lang="ts">
  import { formatTime, isNewer, isStale } from "./board";
  import ColumnView from "./ColumnView.svelte";
  import Counters from "./Counters.svelte";
  import { idleMs, landingNeighbour, moves, scrollDelta, settleMs, withinReach } from "./follow";
  import { currentPace, lessMotion, setPace } from "./motion";
  import { stepMs, steps } from "./queue";
  import TypingLine from "./TypingLine.svelte";
  import { latestLine, lineText, newCards, speedup, withoutPending } from "./typing";
  import type { LabelDef, Snapshot } from "./types";

  // Until the event stream (step 3) the page asks for the board on a period;
  // the server answers 304 while nothing changed.
  const pollMs = 10_000;
  const url = "/workshop/api/board";

  // `snapshot` is the board shown; `received` the newest from the server.
  // They differ while the queue steps from one to the other.
  let snapshot = $state<Snapshot | null>(null);
  let received: Snapshot | null = null;
  let queue: Snapshot[] = [];
  let playing = false;
  // Grows whenever a new board replaces the queue: a step taken before that
  // and still waiting for its scroll is dropped.
  let generation = 0;
  let failed = $state(false);
  let now = $state(new Date());
  // New cards wait off the board while their line is typed (plan decision 15).
  let pending = $state(new Set<string>());
  let typist: ReturnType<typeof TypingLine> | undefined = $state();
  let strip: HTMLDivElement | undefined = $state();
  // When the visitor last touched the page: the view follows only after idleMs.
  let touchedAt = 0;
  let loading = false;

  const labels = $derived(new Map<string, LabelDef>((snapshot?.labels ?? []).map((l) => [l.name, l])));
  const stale = $derived(snapshot !== null && isStale(snapshot.loaded_at, now));
  const columns = $derived((snapshot?.columns ?? []).map((column) => withoutPending(column, pending)));

  // A card about to land out of sight: scroll the page (or the strip of
  // columns on a narrow screen) to the landing spot first, then let it fly.
  async function follow(next: Snapshot): Promise<void> {
    if (!snapshot || !strip || lessMotion() || document.hidden || Date.now() - touchedAt < idleMs) return;
    const move = moves(snapshot, next).find((m) => !pending.has(m.id));
    if (!move) return;
    const column = document.querySelector<HTMLElement>(`[data-status="${CSS.escape(move.to)}"]`);
    if (!column) return;
    const near = landingNeighbour(snapshot, next, move);
    const neighbour = near && column.querySelector<HTMLElement>(`[data-card="${CSS.escape(near.id)}"]`);
    let top: number;
    let bottom: number;
    if (neighbour) {
      const box = neighbour.getBoundingClientRect();
      top = near.above ? box.top : box.bottom;
      bottom = top + box.height;
    } else {
      const list = (column.querySelector(".cards") ?? column).getBoundingClientRect();
      top = list.top;
      bottom = list.top + 120;
    }
    let dy = scrollDelta(top, bottom, innerHeight, 80);
    let dx = 0;
    if (strip.scrollWidth > strip.clientWidth + 1) {
      const view = strip.getBoundingClientRect();
      const box = column.getBoundingClientRect();
      dx = scrollDelta(box.left - view.left, box.right - view.left, strip.clientWidth, 0);
    }
    // Too far down to follow: the page stays, but on a narrow screen the strip
    // still turns to the column the card goes to.
    if (!withinReach(dy, innerHeight)) dy = 0;
    if (dx === 0 && dy === 0) return;
    if (dx !== 0) strip.scrollBy({ left: dx, behavior: "smooth" });
    if (dy !== 0) scrollBy({ top: dy, behavior: "smooth" });
    await wait(settleMs / currentPace());
  }

  const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

  // A hidden tab and less motion get the result at once.
  const still = () => document.hidden || lessMotion();

  function show(next: Snapshot): void {
    const fresh = typist ? newCards(received, next) : [];
    received = next;
    if (fresh.length > 0 && typist) {
      pending = new Set([...pending, ...fresh.map((card) => card.id)]);
      typist.enqueue(fresh.map((card) => ({ id: card.id, text: lineText(card) })));
    }
    if (!snapshot || still()) {
      queue = [];
      snapshot = next;
      return;
    }
    // From what is shown to the newest: the steps left of an older queue
    // are replaced, not added to.
    queue = steps(snapshot, next);
    generation++;
    if (!playing) void play();
  }

  async function play(): Promise<void> {
    playing = true;
    try {
      while (queue.length > 0) {
        if (still()) {
          snapshot = queue.at(-1)!;
          queue = [];
          break;
        }
        const step = queue.shift()!;
        const mine = generation;
        setPace(speedup(queue.length + 1));
        await follow(step);
        if (mine !== generation) continue;
        snapshot = step;
        if (queue.length > 0) await wait(stepMs / currentPace());
      }
    } finally {
      playing = false;
      setPace(1);
    }
  }

  // The typing line appears with the first board; it opens with the card
  // added last (the owner, 20.12.2026), so it is never blank on arrival.
  let opened = false;
  $effect(() => {
    if (opened || !typist || !snapshot) return;
    opened = true;
    const line = latestLine(snapshot);
    if (line) typist.seed(line);
  });

  function typed(id: string): void {
    const rest = new Set(pending);
    rest.delete(id);
    pending = rest;
  }

  async function load(): Promise<void> {
    if (loading) return;
    loading = true;
    try {
      const resp = await fetch(url, { cache: "no-cache", headers: { Accept: "application/json" } });
      if (resp.status === 503) return; // the service is still loading the board
      if (!resp.ok) throw new Error(`${resp.status}`);
      const next = (await resp.json()) as Snapshot;
      if (isNewer(received, next)) show(next);
      failed = false;
    } catch {
      failed = true;
    } finally {
      now = new Date();
      loading = false;
    }
  }

  $effect(() => {
    void load();
    const timer = setInterval(() => {
      if (document.visibilityState === "visible") void load();
    }, pollMs);
    const onVisible = () => {
      if (document.visibilityState === "visible") void load();
    };
    document.addEventListener("visibilitychange", onVisible);
    // Our own smooth scroll fires no wheel, touch, key or pointer event.
    const touched = () => {
      touchedAt = Date.now();
    };
    const touches = ["wheel", "touchstart", "keydown", "pointerdown"] as const;
    for (const name of touches) addEventListener(name, touched, { passive: true });
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
      for (const name of touches) removeEventListener(name, touched);
    };
  });
</script>

<main class="wrap">
  <div class="intro">
    <h1>Доска</h1>
    {#if snapshot}
      <Counters counters={snapshot.counters} />
      <p class={["status", { warn: stale || failed }]} role="status">
        {#if failed}
          Нет связи с сервером, данные на {formatTime(snapshot.loaded_at)}
        {:else if stale}
          Данные на {formatTime(snapshot.loaded_at)}: GitHub пока не отвечает
        {:else}
          Обновлено в {formatTime(snapshot.loaded_at)}
        {/if}
      </p>
    {/if}
  </div>
  {#if snapshot}
    <TypingLine bind:this={typist} onsent={typed} />
    <div class="columns" bind:this={strip}>
      {#each columns as column (column.status)}
        <ColumnView {column} {labels} />
      {/each}
    </div>
  {:else}
    <p class="loading" role="status">
      {failed ? "Нет связи с сервером, пробую ещё раз…" : "Загружаю доску…"}
    </p>
  {/if}
</main>

<style>
  .wrap {
    max-width: 1760px;
    margin: 0 auto;
    padding: 0 var(--gutter);
  }
  .intro {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 12px 48px;
    padding: 44px 0 16px;
  }
  h1 {
    margin: 0;
    font-size: 34px;
    font-weight: 300;
    line-height: 1.1;
    letter-spacing: -0.015em;
  }
  .status {
    margin: 0 0 0 auto;
    color: var(--ink-3);
    font-size: 13px;
  }
  .status.warn {
    color: var(--alert);
  }
  .columns {
    display: grid;
    grid-template-columns: repeat(6, minmax(0, 1fr));
    gap: 40px;
    padding-bottom: 80px;
  }
  .loading {
    color: var(--ink-3);
  }
  @media (max-width: 1400px) {
    .columns {
      gap: 28px;
    }
  }
  /* Narrow screens: the columns scroll sideways, one snap per column. */
  @media (max-width: 1100px) {
    .columns {
      grid-template-columns: repeat(6, 260px);
      overflow-x: auto;
      scroll-snap-type: x mandatory;
      scroll-padding: 0 var(--gutter);
      margin: 0 calc(-1 * var(--gutter));
      padding: 0 var(--gutter) 40px;
      gap: 24px;
    }
    .columns > :global(*) {
      scroll-snap-align: start;
    }
  }
  @media (max-width: 720px) {
    .intro {
      padding: 28px 0 12px;
      gap: 16px;
    }
    h1 {
      font-size: 28px;
    }
    .status {
      margin-left: 0;
    }
    .columns {
      grid-template-columns: repeat(6, 84vw);
    }
  }
</style>
