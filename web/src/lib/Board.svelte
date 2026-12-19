<script lang="ts">
  import { formatTime, isNewer, isStale } from "./board";
  import ColumnView from "./ColumnView.svelte";
  import Counters from "./Counters.svelte";
  import TypingLine from "./TypingLine.svelte";
  import { lineText, newCards, withoutPending } from "./typing";
  import type { LabelDef, Snapshot } from "./types";

  // Until the event stream (step 3) the page asks for the board on a period;
  // the server answers 304 while nothing changed.
  const pollMs = 10_000;
  const url = "/workshop/api/board";

  let snapshot = $state<Snapshot | null>(null);
  let failed = $state(false);
  let now = $state(new Date());
  // New cards wait off the board while their line is typed (plan decision 15).
  let pending = $state(new Set<string>());
  let typist: ReturnType<typeof TypingLine> | undefined = $state();

  const labels = $derived(new Map<string, LabelDef>((snapshot?.labels ?? []).map((l) => [l.name, l])));
  const stale = $derived(snapshot !== null && isStale(snapshot.loaded_at, now));
  const columns = $derived((snapshot?.columns ?? []).map((column) => withoutPending(column, pending)));

  function show(next: Snapshot): void {
    const fresh = typist ? newCards(snapshot, next) : [];
    snapshot = next;
    if (fresh.length === 0 || !typist) return;
    pending = new Set([...pending, ...fresh.map((card) => card.id)]);
    typist.enqueue(fresh.map((card) => ({ id: card.id, text: lineText(card) })));
  }

  function typed(id: string): void {
    const rest = new Set(pending);
    rest.delete(id);
    pending = rest;
  }

  async function load(): Promise<void> {
    try {
      const resp = await fetch(url, { cache: "no-cache", headers: { Accept: "application/json" } });
      if (resp.status === 503) return; // the service is still loading the board
      if (!resp.ok) throw new Error(`${resp.status}`);
      const next = (await resp.json()) as Snapshot;
      if (isNewer(snapshot, next)) show(next);
      failed = false;
    } catch {
      failed = true;
    } finally {
      now = new Date();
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
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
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
    <div class="columns">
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
