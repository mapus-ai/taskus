<script lang="ts">
  import { issueRef, progressPercent } from "./board";
  import PriorityIcon from "./PriorityIcon.svelte";
  import type { Card, LabelDef } from "./types";

  // A task as a line of text: title, then a grey line of facts. Colour only
  // marks a bug; the other labels are words.
  let { card, labels }: { card: Card; labels: Map<string, LabelDef> } = $props();
  const bug = $derived((card.labels ?? []).includes("bug"));
  const words = $derived(
    (card.labels ?? [])
      .filter((name) => name !== "bug")
      .map((name) => labels.get(name)?.title)
      .filter((title): title is string => title !== undefined),
  );
</script>

<article class={["card", { hidden: card.hidden }]}>
  {#if card.hidden}
    <p class="title">Задача скрыта</p>
  {:else}
    <p class="title" title={card.title}>{card.title}</p>
  {/if}

  <p class="meta">
    <PriorityIcon value={card.priority} />
    <span>{issueRef({ number: card.number, repo: card.repo })}</span>
    {#if card.parent}
      <span>шаг {issueRef(card.parent)}</span>
    {/if}
    {#if bug}
      <span class="bug">{labels.get("bug")?.title ?? "Баг"}</span>
    {/if}
    {#each words as word (word)}
      <span>{word}</span>
    {/each}
    {#if card.assignee}
      <span class="who" title="Исполнитель: {card.assignee}">{card.assignee}</span>
    {/if}
  </p>

  {#if card.sub}
    <div class="sub" title="Подзадачи: закрыто {card.sub.done} из {card.sub.total}">
      <span class="bar"><span class="fill" style:width="{progressPercent(card.sub)}%"></span></span>
      <span class="of">{card.sub.done} из {card.sub.total}</span>
    </div>
  {/if}
</article>

<style>
  .card {
    padding: 18px 0 20px;
    border-bottom: 1px solid var(--line-soft);
  }
  .title {
    margin: 0;
    line-height: 1.45;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    overflow: hidden;
  }
  .hidden .title {
    color: var(--ink-3);
    font-style: italic;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 14px;
    margin: 10px 0 0;
    color: var(--ink-3);
    font-size: 12.5px;
  }
  .meta :global(.prio) {
    margin-right: -6px;
  }
  .bug {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--alert);
  }
  .bug::before {
    content: "";
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: currentColor;
  }
  .who {
    color: var(--ink-2);
  }
  .sub {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-top: 12px;
    color: var(--ink-3);
    font-size: 12px;
  }
  .bar {
    flex: 1;
    max-width: 160px;
    height: 3px;
    border-radius: 2px;
    background: var(--bar);
    overflow: hidden;
  }
  .fill {
    display: block;
    height: 100%;
    background: var(--bar-fill);
  }
  .of {
    min-width: 52px;
    white-space: nowrap;
  }
</style>
