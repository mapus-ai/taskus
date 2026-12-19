<script lang="ts">
  import { columnAccent, formatCount } from "./board";
  import CardView from "./CardView.svelte";
  import { plural } from "./plural";
  import type { Column, LabelDef } from "./types";

  let { column, labels }: { column: Column; labels: Map<string, LabelDef> } = $props();
  const id = $derived(`col-${column.status.replace(/\W+/g, "-").toLowerCase()}`);
</script>

<section class="col" aria-labelledby={id}>
  <header>
    <span class="dot" style:background-color={columnAccent(column.status)}></span>
    <h2 {id}>{column.title}</h2>
    <span class="count" title="{column.count} {plural(column.count, 'задача', 'задачи', 'задач')}">
      {formatCount(column.count)}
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
    display: flex;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
    background: #eaeff5;
    border: 1px solid #dde5ee;
    border-radius: 10px;
  }
  header {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 12px 8px;
    flex: none;
  }
  .dot {
    width: 10px;
    height: 10px;
    border-radius: 50%;
    flex: none;
  }
  h2 {
    margin: 0;
    font-size: 14px;
    font-weight: 700;
    line-height: 1.25;
    overflow-wrap: break-word;
    min-width: 0;
  }
  @media (max-width: 1500px) {
    h2 {
      font-size: 13px;
    }
  }
  .count {
    margin-left: auto;
    min-width: 24px;
    padding: 0 7px;
    border-radius: 999px;
    background: #d6dfe9;
    color: var(--brand-dark);
    font-size: 12px;
    font-weight: 700;
    line-height: 20px;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  .cards {
    list-style: none;
    margin: 0;
    padding: 2px 8px 8px;
    display: flex;
    flex-direction: column;
    gap: 6px;
    overflow-y: auto;
    overscroll-behavior: contain;
    flex: 1;
    min-height: 0;
    scrollbar-width: thin;
  }
  .empty {
    margin: 4px 12px 12px;
    color: var(--faint);
    font-size: 13px;
  }
</style>
