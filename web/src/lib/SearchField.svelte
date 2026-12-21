<script lang="ts">
  import { plural } from "./plural";

  // The search line of the board (mapus#3286): a magnifier, the words, then,
  // while something is typed, how many cards are found and a button to clear.
  let { value = $bindable(""), found }: { value: string; found: number } = $props();
  let input: HTMLInputElement | undefined = $state();
  const active = $derived(value.trim() !== "");

  function clear(): void {
    value = "";
    input?.focus();
  }

  function onkeydown(e: KeyboardEvent): void {
    if (e.key === "Escape" && value !== "") {
      e.preventDefault();
      value = "";
    }
  }
</script>

<div class="search" role="search">
  <svg class="glass" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
    <circle cx="6.75" cy="6.75" r="4.75" />
    <path d="M10.25 10.25 14 14" />
  </svg>
  <input
    bind:this={input}
    bind:value
    {onkeydown}
    type="search"
    placeholder="Номер, родитель, название, исполнитель"
    aria-label="Поиск по доске"
    autocomplete="off"
    spellcheck="false"
    enterkeyhint="search"
  />
  {#if active}
    <span class="found" title="Найдено: {found} {plural(found, 'задача', 'задачи', 'задач')}">{found}</span>
  {/if}
  {#if value !== ""}
    <button type="button" class="clear" aria-label="Очистить поиск" onclick={clear}>
      <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
        <circle cx="8" cy="8" r="7" />
        <path d="M5.5 5.5l5 5m0-5-5 5" />
      </svg>
    </button>
  {/if}
  <span class="announce" aria-live="polite">
    {active ? `Найдено: ${found} ${plural(found, "задача", "задачи", "задач")}` : ""}
  </span>
</div>

<style>
  .search {
    position: relative;
    display: flex;
    align-items: center;
    gap: 8px;
    height: 36px;
    margin: 0 0 28px;
    padding: 0 6px 0 12px;
    color: var(--ink);
    background: var(--bg);
    border: 1px solid var(--line);
    border-radius: 6px;
  }
  .search:hover {
    border-color: var(--faint);
  }
  /* Focus as in the shared forms: a two-pixel line of ink. */
  .search:focus-within {
    border-color: var(--ink);
    outline: 1px solid var(--ink);
    outline-offset: -2px;
  }
  .glass {
    flex: none;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.5;
    stroke-linecap: round;
  }
  input {
    flex: 1;
    min-width: 0;
    height: 100%;
    margin: 0;
    padding: 0;
    font: inherit;
    font-size: 14px;
    color: var(--ink);
    background: transparent;
    border: 0;
    outline: none;
    appearance: none;
  }
  input::placeholder {
    color: var(--ink-3);
    opacity: 1;
  }
  input::-webkit-search-cancel-button,
  input::-webkit-search-decoration {
    appearance: none;
  }
  .found {
    flex: none;
    min-width: 20px;
    padding: 0 6px;
    box-sizing: border-box;
    border-radius: 10px;
    background: var(--line-soft);
    color: var(--ink-2);
    font-size: 12px;
    line-height: 20px;
    text-align: center;
  }
  .clear {
    flex: none;
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    margin: 0;
    padding: 0;
    color: var(--ink-2);
    background: none;
    border: 0;
    border-radius: 4px;
    cursor: pointer;
  }
  .clear:hover {
    color: var(--ink);
  }
  .clear:focus-visible {
    outline: 2px solid var(--ink);
    outline-offset: -2px;
  }
  .clear circle {
    fill: currentColor;
  }
  .clear path {
    fill: none;
    stroke: var(--bg);
    stroke-width: 1.5;
    stroke-linecap: round;
  }
  .announce {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  @media (max-width: 720px) {
    .search {
      margin-bottom: 20px;
    }
    /* 16 px: a phone does not zoom the page into a smaller field. */
    input {
      font-size: 16px;
    }
  }
</style>
