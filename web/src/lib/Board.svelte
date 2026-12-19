<script lang="ts">
  import { formatTime, isNewer, isStale } from "./board";
  import ColumnView from "./ColumnView.svelte";
  import Counters from "./Counters.svelte";
  import type { LabelDef, Snapshot } from "./types";

  // Until the event stream (step 3) the page asks for the board on a period;
  // the server answers 304 while nothing changed.
  const pollMs = 15_000;
  const url = "/workshop/api/board";

  let snapshot = $state<Snapshot | null>(null);
  let failed = $state(false);
  let now = $state(new Date());

  const labels = $derived(new Map<string, LabelDef>((snapshot?.labels ?? []).map((l) => [l.name, l])));
  const stale = $derived(snapshot !== null && isStale(snapshot.loaded_at, now));

  async function load(): Promise<void> {
    try {
      const resp = await fetch(url, { cache: "no-cache", headers: { Accept: "application/json" } });
      if (resp.status === 503) return; // the service is still loading the board
      if (!resp.ok) throw new Error(`${resp.status}`);
      const next = (await resp.json()) as Snapshot;
      if (isNewer(snapshot, next)) snapshot = next;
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

<main class="page">
  {#if snapshot}
    <div class="summary">
      <Counters counters={snapshot.counters} />
      <p class={["status", { warn: stale || failed }]} role="status">
        {#if failed}
          Нет связи с сервером · данные на {formatTime(snapshot.loaded_at)}
        {:else if stale}
          Данные на {formatTime(snapshot.loaded_at)}: GitHub пока не отвечает
        {:else}
          Обновлено в {formatTime(snapshot.loaded_at)}
        {/if}
      </p>
    </div>
    <div class="columns">
      {#each snapshot.columns as column (column.status)}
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
  .page {
    flex: 1;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .summary {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    justify-content: space-between;
    gap: 8px 16px;
    padding: 14px 16px 12px;
    flex: none;
  }
  .status {
    margin: 0;
    font-size: 12.5px;
    color: var(--muted);
  }
  .status.warn {
    color: #9a3412;
  }
  .columns {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: repeat(6, minmax(188px, 1fr));
    gap: 10px;
    padding: 0 16px 16px;
    overflow-x: auto;
  }
  .loading {
    padding: 24px 16px;
    color: var(--muted);
  }
  @media (max-width: 720px) {
    .summary {
      padding: 12px 12px 10px;
    }
    .columns {
      grid-template-columns: repeat(6, 84vw);
      padding: 0 12px 12px;
      scroll-snap-type: x mandatory;
      scroll-padding: 0 12px;
    }
    .columns > :global(*) {
      scroll-snap-align: start;
    }
  }
</style>
