<script lang="ts">
  import { priorityInfo } from "./board";

  // Medium is the default of the board and is not drawn: only what stands
  // out from it gets a mark.
  let { value }: { value: string } = $props();
  const info = $derived(priorityInfo(value));
</script>

{#if info.key !== "medium"}
  <svg class="prio {info.key}" viewBox="0 0 16 16" width="14" height="14" role="img" aria-label="Приоритет: {info.label}">
    <title>Приоритет: {info.label}</title>
    {#if info.key === "urgent"}
      <path d="M3 9 8 5l5 4M3 13 8 9l5 4" />
    {:else if info.key === "high"}
      <path d="M3 11 8 7l5 4" />
    {:else}
      <path d="M3 6 8 10l5-4" />
    {/if}
  </svg>
{/if}

<style>
  .prio {
    flex: none;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.6;
    stroke-linecap: round;
    stroke-linejoin: round;
    color: var(--ink-2);
  }
  .urgent {
    color: var(--alert);
  }
  .low {
    color: var(--faint);
  }
</style>
