<script lang="ts">
  import { chipBackground, chipBorder, initial, issueRef, progressPercent, safeColor } from "./board";
  import PriorityIcon from "./PriorityIcon.svelte";
  import type { Card, LabelDef } from "./types";

  let { card, labels }: { card: Card; labels: Map<string, LabelDef> } = $props();
  const chips = $derived(
    (card.labels ?? []).map((name) => labels.get(name)).filter((d): d is LabelDef => d !== undefined),
  );
</script>

<article class={["card", { hidden: card.hidden }]}>
  <div class="meta">
    <span class="num">{issueRef({ number: card.number, repo: card.repo })}</span>
    {#if card.parent}
      <span class="step">шаг {issueRef(card.parent)}</span>
    {/if}
    <span class="spacer"></span>
    <PriorityIcon value={card.priority} />
  </div>

  {#if card.hidden}
    <p class="title">Задача скрыта</p>
  {:else}
    <p class="title" title={card.title}>{card.title}</p>
  {/if}

  {#if chips.length > 0}
    <ul class="chips" aria-label="Метки">
      {#each chips as chip (chip.name)}
        <li
          style:color={safeColor(chip.color)}
          style:background-color={chipBackground(chip.color)}
          style:border-color={chipBorder(chip.color)}
        >
          {chip.title}
        </li>
      {/each}
    </ul>
  {/if}

  {#if card.sub || card.assignee}
    <div class="foot">
      {#if card.sub}
        <div class="sub" title="Подзадачи: закрыто {card.sub.done} из {card.sub.total}">
          <span class="bar"><span class="fill" style:width="{progressPercent(card.sub)}%"></span></span>
          <span class="of">{card.sub.done} из {card.sub.total}</span>
        </div>
      {/if}
      {#if card.assignee}
        <span class="who" title="Исполнитель: {card.assignee}">
          <span class="avatar" aria-hidden="true">{initial(card.assignee)}</span>
          <span class="name">{card.assignee}</span>
        </span>
      {/if}
    </div>
  {/if}
</article>

<style>
  .card {
    background: var(--card);
    border: 1px solid var(--line);
    border-radius: var(--radius);
    padding: 8px 10px 9px;
    box-shadow: 0 1px 1px rgb(10 35 64 / 4%);
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
    min-width: 0;
  }
  .num {
    font-weight: 500;
  }
  .step {
    color: var(--faint);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .spacer {
    flex: 1;
  }
  .title {
    margin: 3px 0 0;
    font-size: 13.5px;
    line-height: 1.35;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 4;
    line-clamp: 4;
    overflow: hidden;
  }
  .hidden .title {
    color: var(--faint);
    font-style: italic;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
    list-style: none;
    margin: 7px 0 0;
    padding: 0;
  }
  .chips li {
    font-size: 11.5px;
    font-weight: 500;
    line-height: 18px;
    padding: 0 7px;
    border: 1px solid;
    border-radius: 999px;
    white-space: nowrap;
  }
  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 6px 10px;
    margin-top: 8px;
    font-size: 12px;
    color: var(--muted);
  }
  .sub {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 92px;
    flex: 1 1 92px;
  }
  .bar {
    flex: 1;
    height: 5px;
    border-radius: 3px;
    background: #e3e9f0;
    overflow: hidden;
    min-width: 36px;
  }
  .fill {
    display: block;
    height: 100%;
    background: #1a7f37;
    border-radius: 3px;
  }
  .of {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .who {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
    max-width: 100%;
  }
  .avatar {
    display: grid;
    place-items: center;
    flex: none;
    width: 18px;
    height: 18px;
    border-radius: 50%;
    background: var(--brand-line);
    color: var(--brand-dark);
    font-size: 10.5px;
    font-weight: 700;
  }
  .name {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
