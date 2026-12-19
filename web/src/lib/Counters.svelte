<script lang="ts">
  import RollingNumber from "./RollingNumber.svelte";
  import type { Counters } from "./types";

  let { counters }: { counters: Counters } = $props();
  const items = $derived([
    { label: "выполнено", value: counters.done },
    { label: "за сутки", value: counters.day },
    { label: "за 7 дней", value: counters.week },
    { label: "за 30 дней", value: counters.month },
  ]);
</script>

<dl class="counters">
  {#each items as item (item.label)}
    <div>
      <dt>{item.label}</dt>
      <dd><RollingNumber value={item.value} /></dd>
    </div>
  {/each}
</dl>

<style>
  .counters {
    display: flex;
    flex-wrap: wrap;
    gap: 8px 32px;
    margin: 0;
    color: var(--ink-3);
  }
  .counters div {
    display: flex;
    flex-direction: row-reverse;
    justify-content: flex-end;
    align-items: baseline;
    gap: 6px;
  }
  dd {
    margin: 0;
    color: var(--ink);
    font-weight: 500;
  }
  @media (max-width: 720px) {
    .counters {
      display: grid;
      grid-template-columns: 1fr 1fr;
      gap: 8px 16px;
      width: 100%;
    }
  }
</style>
