<script lang="ts">
  // A count whose changed digits roll like an odometer: the old digit leaves
  // and the new one comes in, upwards when the count grows and downwards
  // when it falls. Unchanged digits stay still. With reduced motion the
  // count just changes.
  import { untrack } from "svelte";
  import { fly } from "svelte/transition";
  import { cubicOut } from "svelte/easing";
  import { digitSlots, formatCount } from "./board";

  let { value }: { value: number } = $props();

  // The value the digits show before this update: kept after each render,
  // so the transitions of an update compare the new value with it.
  let shown = $state(untrack(() => value));
  const up = $derived(value >= shown);
  $effect(() => {
    shown = value;
  });
  const text = $derived(formatCount(value));
  const slots = $derived(digitSlots(text));

  const duration = 520;
  const stagger = 45;

  function still(): boolean {
    return typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
  }

  function roll(node: Element, { place, leaving }: { place: number; leaving: boolean }) {
    // Entering digits come from below on growth; leaving ones go up.
    const from = up === leaving ? "-100%" : "100%";
    return fly(node, {
      y: from,
      opacity: 0,
      duration: still() ? 0 : duration,
      delay: still() ? 0 : place * stagger,
      easing: cubicOut,
    });
  }
</script>

<span class="number">
  <span class="text">{text}</span>
  <span class="digits" aria-hidden="true">
    {#each slots as slot (slot.key)}
      {#if slot.place >= 0}
        <span class="slot">
          {#key slot.char}
            <span
              class="digit"
              in:roll={{ place: slot.place, leaving: false }}
              out:roll={{ place: slot.place, leaving: true }}>{slot.char}</span
            >
          {/key}
        </span>
      {:else}
        <span class="sep">{slot.char}</span>
      {/if}
    {/each}
  </span>
</span>

<style>
  /* relative: the hidden text is placed inside the number, not at the edge
     of the sideways-scrolling columns, where it would widen the page. */
  .number {
    position: relative;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  /* The text is for screen readers and copying; the digits are drawn. */
  .text {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .digits {
    display: inline-flex;
    align-items: baseline;
  }
  /* Both digits of a change share one cell; clip-path keeps the baseline,
     unlike overflow. */
  .slot {
    display: inline-grid;
    clip-path: inset(0 -0.1em);
  }
  .digit {
    grid-area: 1 / 1;
  }
</style>
