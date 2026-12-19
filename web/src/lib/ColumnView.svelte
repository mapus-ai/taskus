<script lang="ts">
  import RollingNumber from "./RollingNumber.svelte";
  import CardView from "./CardView.svelte";
  import { plural } from "./plural";
  import type { Column, LabelDef } from "./types";

  let { column, labels }: { column: Column; labels: Map<string, LabelDef> } = $props();
  const id = $derived(`col-${column.status.replace(/\W+/g, "-").toLowerCase()}`);
</script>

<section class="col" aria-labelledby={id}>
  <header>
    <h2 {id}>{column.title}</h2>
    <span class="count" title="{column.count} {plural(column.count, 'задача', 'задачи', 'задач')}">
      <RollingNumber value={column.count} />
    </span>
  </header>
  {#if column.cards.length > 0}
    <ul class="cards">
      {#each column.cards as card (card.id)}
        <li><CardView {card} {labels} /></li>
      {/each}
    </ul>
  {:else}
    <p class="empty">Пусто</p>
  {/if}
</section>

<style>
  .col {
    min-width: 0;
  }
  header {
    position: sticky;
    top: 0;
    z-index: 1;
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 12px;
    padding: 12px 0 14px;
    background: var(--bg);
    border-bottom: 1px solid var(--line);
  }
  h2 {
    margin: 0;
    font-size: 14px;
    font-weight: 500;
    line-height: 1.3;
    overflow-wrap: break-word;
    min-width: 0;
  }
  .count {
    color: var(--ink-3);
  }
  .cards {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .empty {
    margin: 18px 0;
    color: var(--faint);
  }
  @media (max-width: 1100px) {
    header {
      position: static;
    }
  }
</style>
