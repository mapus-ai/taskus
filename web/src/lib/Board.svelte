<script lang="ts">
  import { formatTime, isNewer, isStale } from "./board";
  import { base } from "./base";
  import ColumnView from "./ColumnView.svelte";
  import Counters from "./Counters.svelte";
  import { addressDelayMs, filterColumn, queryWords, readQuery, withQuery } from "./search";
  import SearchField from "./SearchField.svelte";
  import { caption, type FaceEvent, type Status } from "./face";
  import FaceView from "./FaceView.svelte";
  import { applyChange, changeNames, retryDelay, withHead, type Change, type Head } from "./events";
  import { catchUp, catchingUp, currentPace, instant, setPace } from "./motion";
  import { stepMs, steps } from "./queue";
  import TypingLine from "./TypingLine.svelte";
  import { catchUpMs, lineText, newCards, speedup, withoutPending } from "./typing";
  import type { Column, LabelDef, Snapshot } from "./types";

  // Changes come by the stream /events (step 3). While it is down (an old
  // proxy, the service restarting, a browser without EventSource) the page
  // asks for the board on a period; the server answers 304 while nothing
  // changed.
  const pollMs = 10_000;
  const url = `${base}/api/board`;
  const statusUrl = `${base}/api/status`;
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
  let failed = $state(false);
  let now = $state(new Date());
  // New cards wait off the board while their line is typed (plan decision 15).
  let pending = $state(new Set<string>());
  let typist: ReturnType<typeof TypingLine> | undefined = $state();
  let face: ReturnType<typeof FaceView> | undefined = $state();
  let faceVersion = 0;
  let loading = false;
  // When the stream last said anything; 0 while it is not open.
  let heardAt = 0;
  // The columns of `received` with the changes of the batch played so far;
  // the head of the batch makes them the next board.
  let draft: Column[] | null = null;
  // The page may have missed changes and has not read a board since: the next
  // one is a catch-up however late it comes.
  let behind = false;

  // The boards that come now are a catch-up (motion.ts, instant): they are
  // shown at once, without steps, flights and typed lines. So is what an
  // older queue has not played yet.
  function quiet(): void {
    catchUp(catchUpMs);
    const last = queue.at(-1);
    queue = [];
    if (last) snapshot = last;
    typist?.settle();
  }

  const labels = $derived(new Map<string, LabelDef>((snapshot?.labels ?? []).map((l) => [l.name, l])));
  const stale = $derived(snapshot !== null && isStale(snapshot.loaded_at, now));
  // The search filters what is shown, nothing else: the queue, the typing
  // line and the flights keep working on the whole board.
  let query = $state(readQuery(location.search));
  const words = $derived(queryWords(query));
  const columns = $derived(
    (snapshot?.columns ?? []).map((column) => filterColumn(withoutPending(column, pending), words)),
  );
  const found = $derived(columns.reduce((n, column) => n + column.cards.length, 0));

  const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

  function show(next: Snapshot): void {
    if (behind) {
      behind = false;
      quiet();
    }
    const fresh = typist && !document.hidden && !catchingUp() ? newCards(received, next) : [];
    received = next;
    if (fresh.length > 0 && typist) {
      pending = new Set([...pending, ...fresh.map((card) => card.id)]);
      typist.enqueue(fresh.map((card) => ({ id: card.id, text: lineText(card) })));
    }
    if (!snapshot || instant()) {
      queue = [];
      snapshot = next;
      return;
    }
    // From what is shown to the newest: the steps left of an older queue
    // are replaced, not added to.
    queue = steps(snapshot, next);
    if (!playing) void play();
  }

  // The steps of the queue, one by one. The page never scrolls by itself: a
  // card flies to its place wherever the visitor looks (the owner, 22.12.2026).
  async function play(): Promise<void> {
    playing = true;
    try {
      while (queue.length > 0) {
        if (instant()) {
          snapshot = queue.at(-1)!;
          queue = [];
          break;
        }
        const step = queue.shift()!;
        setPace(speedup(queue.length + 1));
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

  // The face (face.ts): a newer state moves it; news during a catch-up (the
  // stream opened again and replays what was missed) is not news.
  function faceState(st: Status): void {
    if (st.version === faceVersion && faceVersion !== 0) return;
    faceVersion = st.version;
    face?.update(st.metrics);
  }

  function faceNews(e: FaceEvent): void {
    if (document.hidden || catchingUp()) return;
    face?.react(e);
  }

  // Without the stream the face asks for its state with the board.
  let statusTag = "";
  async function loadStatus(): Promise<void> {
    try {
      const headers: Record<string, string> = { Accept: "application/json" };
      if (statusTag) headers["If-None-Match"] = statusTag;
      const resp = await fetch(statusUrl, { cache: "no-cache", headers });
      if (resp.status !== 200) return; // 304 unchanged, 503 still loading
      statusTag = resp.headers.get("ETag") ?? "";
      faceState((await resp.json()) as Status);
    } catch {
      // The board says what is wrong with the connection; the face keeps its last state.
    }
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
      behind = false;
      failed = false;
      void loadStatus();
    } catch {
      behind = true;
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
      source.addEventListener("open", () => {
        behind = false;
        quiet();
      });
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
      source.addEventListener("status", (e) => {
        heard();
        faceState(JSON.parse((e as MessageEvent<string>).data) as Status);
      });
      source.addEventListener("face.event", (e) => {
        heard();
        faceNews(JSON.parse((e as MessageEvent<string>).data) as FaceEvent);
      });
      // EventSource comes back by itself after a drop; a refusal (429, 503,
      // a proxy without the route) closes it for good: try again a little
      // later, then less often (retryDelay), and poll meanwhile.
      source.onerror = () => {
        heardAt = 0;
        draft = null;
        behind = true;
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
      if (alive()) return;
      behind = true;
      void load();
    };
    document.addEventListener("visibilitychange", onVisible);
    // Back from the history (bfcache): the page shows what it had; what came
    // meanwhile is a catch-up too.
    const onShow = (e: PageTransitionEvent) => {
      if (e.persisted) quiet();
    };
    addEventListener("pageshow", onShow);
    return () => {
      unlisten();
      clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
      removeEventListener("pageshow", onShow);
    };
  });
</script>

<main class="wrap">
  <div class="intro">
    <a class="face" href={`${base}/face`} aria-label={`Лицо доски: ${caption}. Что значат черты лица`}>
      <FaceView bind:this={face} />
      <span class="caption">{caption}</span>
    </a>
    <h1>Задачи</h1>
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
    <SearchField bind:value={query} {found} />
    <TypingLine bind:this={typist} onsent={typed} />
    <div class="columns">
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
  /* The face and the block «Задачи» side by side: the face as wide as it is
     drawn, then the gap between blocks of the design (48 px, plan 3309
     «Отступы»); the head of the page starts 44 px down. */
  .intro {
    display: grid;
    grid-template-columns: 132px minmax(0, 1fr);
    column-gap: 48px;
    row-gap: 12px;
    align-items: baseline;
    padding: 44px 0 16px;
  }
  .intro > :global(*) {
    grid-column: 2 / -1;
  }
  .intro > .face {
    grid-column: 1;
    grid-row: 1 / span 3;
    align-self: start;
    display: flex;
    flex-direction: column;
    align-items: center;
    color: var(--ink-3);
    text-decoration: none;
  }
  .face:hover .caption,
  .face:focus-visible .caption {
    color: var(--ink);
  }
  .caption {
    margin-top: 8px;
    font-size: 12px;
    line-height: 1.3;
    text-align: center;
  }
  h1 {
    margin: 0;
    font-size: 34px;
    font-weight: 300;
    line-height: 1.1;
    letter-spacing: -0.015em;
  }
  .status {
    margin: 0;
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
    .intro {
      grid-template-columns: 96px minmax(0, 1fr);
      column-gap: 28px;
    }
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
      grid-template-columns: 72px minmax(0, 1fr);
      padding: 28px 0 12px;
      column-gap: 24px;
    }
    h1 {
      font-size: 28px;
    }
    .columns {
      grid-template-columns: repeat(6, 84vw);
    }
  }
</style>
