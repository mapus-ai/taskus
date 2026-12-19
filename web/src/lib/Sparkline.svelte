<script lang="ts">
  // A small trend of one component's score; all rows share one y range, so
  // the rows compare. The values are in the report tables; this is the shape.
  import { parseDay } from "./quality";

  let {
    values,
    days,
    range,
    label,
  }: { values: (number | null)[]; days: string[]; range: [number, number]; label: string } = $props();

  const w = 120;
  const h = 28;
  const pad = 4;

  const times = $derived(days.map((d) => parseDay(d).getTime()));
  const t0 = $derived(Math.min(...times));
  const t1 = $derived(Math.max(...times));

  function x(i: number): number {
    if (t1 === t0) return w / 2;
    return pad + (((times[i] ?? t0) - t0) / (t1 - t0)) * (w - 2 * pad);
  }
  function y(v: number): number {
    return pad + (1 - (v - range[0]) / (range[1] - range[0])) * (h - 2 * pad);
  }

  // A gap (no score) breaks the line.
  const path = $derived.by(() => {
    let d = "";
    let pen = false;
    values.forEach((v, i) => {
      if (v === null) {
        pen = false;
        return;
      }
      d += `${pen ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`;
      pen = true;
    });
    return d;
  });
  const lastIndex = $derived.by(() => {
    for (let i = values.length - 1; i >= 0; i--) if (values[i] !== null) return i;
    return -1;
  });
</script>

<svg width={w} height={h} viewBox="0 0 {w} {h}" role="img" aria-label={label}>
  <line class="base" x1={pad} x2={w - pad} y1={h - pad} y2={h - pad} />
  <path d={path} />
  {#if lastIndex >= 0}
    <circle cx={x(lastIndex)} cy={y(values[lastIndex] ?? 0)} r="3" />
  {/if}
</svg>

<style>
  svg {
    display: block;
    overflow: visible;
  }
  .base {
    stroke: var(--line-soft);
    stroke-width: 1;
  }
  path {
    fill: none;
    stroke: var(--ink-2);
    stroke-width: 1.5;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  circle {
    fill: var(--ink);
    stroke: var(--bg);
    stroke-width: 2;
  }
</style>
