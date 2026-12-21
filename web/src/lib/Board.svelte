<script lang="ts">
  import { formatTime, isNewer, isStale } from "./board";
  import { base } from "./base";
  import ColumnView from "./ColumnView.svelte";
  import Counters from "./Counters.svelte";
  import { addressDelayMs, filterColumn, queryWords, readQuery, withQuery } from "./search";
  import SearchField from "./SearchField.svelte";
  import { applyChange, changeNames, retryDelay, withHead, type Change, type Head } from "./events";
  import { idleMs, landingNeighbour, moves, scrollDelta, settleMs, withinReach } from "./follow";
  import { currentPace, lessMotion, setPace } from "./motion";
  import { stepMs, steps } from "./queue";
  import TypingLine from "./TypingLine.svelte";
  import { catchUpMs, lineText, newCards, speedup, watching, withoutPending } from "./typing";
  import type { Column, LabelDef, Snapshot } from "./types";

  // Changes come by the stream /events (step 3). While it is down (an old
  // proxy, the service restarting, a browser without EventSource) the page
  // asks for the board on a period; the server answers 304 while nothing
  // changed.
  const pollMs = 10_000;
  const url = `${base}/api/board`;
  const streamUrl = `${base}/events`;
  // The stream is alive while something came within this time: a ping
  // every 25 s and a head after every reload.
  const aliveMs = 60_000;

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
  // When the stream last said anything; 0 while it is not open.
  let heardAt = 0;
  // The columns of `received` with the changes of the batch played so far;
  // the head of the batch makes them the next board.
  let draft: Column[] | null = null;
  // Until then the boards that come are a catch-up (typing.ts, watching):
  // their new cards take their places without a line.
  let quietUntil = 0;
  const quiet = () => {
    quietUntil = Date.now() + catchUpMs;
  };

  const labels = $derived(new Map<string, LabelDef>((snapshot?.labels ?? []).map((l) => [l.name, l])));
  const stale = $derived(snapshot !== null && isStale(snapshot.loaded_at, now));
  // The search filters what is shown, nothing else: the queue, the typing
  // line and the following keep working on the whole board.
  let query = $state(readQuery(location.search));
  const words = $derived(queryWords(query));
  const columns = $derived(
    (snapshot?.columns ?? []).map((column) => filterColumn(withoutPending(column, pending), words)),
  );
  const found = $derived(columns.reduce((n, column) => n + column.cards.length, 0));

  // A card about to land out of sight: scroll the page (or the strip of
  // columns on a narrow screen) to the landing spot first, then let it fly.
  async function follow(next: Snapshot): Promise<void> {
    if (!snapshot || !strip || lessMotion() || document.hidden || Date.now() - touchedAt < idleMs) return;
    // A card the search hides is not followed.
    const move = moves(snapshot, next).find(
      (m) => !pending.has(m.id) && document.querySelector(`[data-card="${CSS.escape(m.id)}"]`) !== null,
    );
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
    const fresh = typist && watching(document.hidden, Date.now(), quietUntil) ? newCards(received, next) : [];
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

  const alive = () => heardAt > 0 && Date.now() - heardAt < aliveMs;

  // The stream: a snapshot first (or, after a drop, the changes since the
  // last event: EventSource sends Last-Event-ID by itself), then changes
  // closed by a head. A change that does not fit the board means the page
  // lost track: it reads the whole board, and the stream goes on.
  function listen(): () => void {
    if (typeof EventSource !== "function") return () => {};
    let source: EventSource | null = null;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let refusals = 0;
    const heard = () => {
      heardAt = Date.now();
      refusals = 0;
      now = new Date();
      failed = false;
    };
    const open = () => {
      source = new EventSource(streamUrl);
      // Opened or opened again: what comes first is the board or the changes
      // missed meanwhile, not news.
      source.addEventListener("open", quiet);
      source.addEventListener("snapshot", (e) => {
        heard();
        draft = null;
        const next = JSON.parse((e as MessageEvent<string>).data) as Snapshot;
        if (isNewer(received, next)) show(next);
      });
      for (const name of changeNames) {
        source.addEventListener(name, (e) => {
          heard();
          if (!received) return;
          const change = JSON.parse((e as MessageEvent<string>).data) as Change;
          draft = applyChange(draft ?? received.columns, name, change);
          if (!draft) void load();
        });
      }
      source.addEventListener("board", (e) => {
        heard();
        const head = JSON.parse((e as MessageEvent<string>).data) as Head;
        const columns = draft;
        draft = null;
        if (!received) return;
        const next = withHead(received, columns ?? received.columns, head);
        if (isNewer(received, next)) show(next);
      });
      source.addEventListener("ping", heard);
      // EventSource comes back by itself after a drop; a refusal (429, 503,
      // a proxy without the route) closes it for good: try again a little
      // later, then less often (retryDelay), and poll meanwhile.
      source.onerror = () => {
        heardAt = 0;
        draft = null;
        if (source?.readyState === EventSource.CLOSED) {
          source = null;
          refusals += 1;
          retry = setTimeout(open, retryDelay(refusals));
        }
      };
    };
    open();
    return () => {
      clearTimeout(retry);
      source?.close();
    };
  }

  // The address follows the query (search.ts, withQuery).
  $effect(() => {
    const next = withQuery(location.href, query);
    const timer = setTimeout(() => {
      if (next !== location.pathname + location.search + location.hash) history.replaceState(history.state, "", next);
    }, addressDelayMs);
    return () => clearTimeout(timer);
  });

  $effect(() => {
    void load();
    const unlisten = listen();
    const timer = setInterval(() => {
      if (document.visibilityState === "visible" && !alive()) void load();
    }, pollMs);
    const onVisible = () => {
      if (document.visibilityState !== "visible") return;
      quiet();
      if (!alive()) void load();
    };
    document.addEventListener("visibilitychange", onVisible);
    // Back from the history (bfcache): the page shows what it had; what came
    // meanwhile is a catch-up too.
    const onShow = (e: PageTransitionEvent) => {
      if (e.persisted) quiet();
    };
    addEventListener("pageshow", onShow);
    // Our own smooth scroll fires no wheel, touch, key or pointer event.
    const touched = () => {
      touchedAt = Date.now();
    };
    const touches = ["wheel", "touchstart", "keydown", "pointerdown"] as const;
    for (const name of touches) addEventListener(name, touched, { passive: true });
    return () => {
      unlisten();
      clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
      removeEventListener("pageshow", onShow);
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
          Данные на {formatTime(snapshot.loaded_at)}: источник не отвечает
        {:else}
          Обновлено в {formatTime(snapshot.loaded_at)}
        {/if}
      </p>
    {/if}
  </div>
  {#if snapshot}
    <TypingLine bind:this={typist} onsent={typed} />
    <SearchField bind:value={query} {found} />
    <div class="columns" bind:this={strip}>
      {#each columns as column (column.status)}
        <ColumnView {column} {labels} searching={words.length > 0} />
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
