<script lang="ts">
  import { formatCount } from "./board";
  import type { Counters } from "./types";

  let { counters }: { counters: Counters } = $props();
  const tiles = $derived([
    { label: "Выполнено всего", value: counters.done, main: true },
    { label: "за сутки", value: counters.day, main: false },
    { label: "за 7 дней", value: counters.week, main: false },
    { label: "за 30 дней", value: counters.month, main: false },
  ]);
</script>

<dl class="counters">
  {#each tiles as tile (tile.label)}
    <div class={["tile", { main: tile.main }]}>
      <dt>{tile.label}</dt>
      <dd>{formatCount(tile.value)}</dd>
    </div>
  {/each}
</dl>

<style>
  .counters {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin: 0;
  }
  .tile {
    display: flex;
    flex-direction: column-reverse;
    padding: 6px 14px 7px;
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: var(--radius);
    min-width: 108px;
  }
  dt {
    font-size: 12px;
    color: var(--muted);
  }
  dd {
    margin: 0;
    font-size: 20px;
    font-weight: 700;
    line-height: 1.2;
    color: var(--brand-dark);
    font-variant-numeric: tabular-nums;
  }
  .main dd {
    color: #1a7f37;
  }
  @media (max-width: 720px) {
    .counters {
      display: grid;
      grid-template-columns: 1fr 1fr;
      width: 100%;
      gap: 6px;
    }
    .tile {
      min-width: 0;
      padding: 5px 10px 6px;
    }
    dd {
      font-size: 18px;
    }
  }
</style>
