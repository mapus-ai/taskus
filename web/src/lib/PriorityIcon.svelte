<script lang="ts">
  import { priorityInfo } from "./board";

  let { value }: { value: string } = $props();
  const info = $derived(priorityInfo(value));
</script>

<svg
  class="prio {info.key}"
  viewBox="0 0 16 16"
  width="16"
  height="16"
  role="img"
  aria-label="Приоритет: {info.label}"
>
  <title>Приоритет: {info.label}</title>
  {#if info.key === "urgent"}
    <path d="M3 9.5 8 5l5 4.5M3 13.5 8 9l5 4.5" />
  {:else if info.key === "high"}
    <path d="M3 10.5 8 6l5 4.5" />
  {:else if info.key === "medium"}
    <path d="M3.5 6.5h9M3.5 10h9" />
  {:else}
    <path d="M3 6 8 10.5 13 6" />
  {/if}
</svg>

<style>
  .prio {
    flex: none;
    fill: none;
    stroke-width: 2;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .urgent {
    stroke: #cf222e;
  }
  .high {
    stroke: #e16f24;
  }
  .medium {
    stroke: #c08a00;
  }
  .low {
    stroke: #6b8fb5;
  }
</style>
