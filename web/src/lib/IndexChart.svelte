<script lang="ts">
  // The quality index over time: one line per methodology version, the
  // 90 % interval as a wash, the last point named. A crosshair snaps to the
  // nearest window; arrows move it from the keyboard. The table below has
  // every value without hovering.
  import { axisLabel, nearest, niceRange, parseDay, spacedLabels, ticks, versionRuns, windowLabel } from "./quality";
  import type { Point } from "./quality";

  let { points, current }: { points: Point[]; current: string } = $props();

  let width = $state(640);
  const height = 240;
  const pad = { top: 16, right: 44, bottom: 28, left: 32 };

  const plotW = $derived(Math.max(120, width - pad.left - pad.right));
  const plotH = height - pad.top - pad.bottom;

  const step = 5;
  const range = $derived(
    niceRange(
      points.flatMap((p) => [p.ci_low ?? p.index, p.ci_high ?? p.index]),
      step,
      0,
      100,
    ),
  );
  const yTicks = $derived(ticks(range[0], range[1], step));

  const times = $derived(points.map((p) => parseDay(p.to).getTime()));
  const t0 = $derived(Math.min(...times));
  const t1 = $derived(Math.max(...times));

  function x(i: number): number {
    if (t1 === t0) return pad.left + plotW / 2;
    return pad.left + (((times[i] ?? t0) - t0) / (t1 - t0)) * plotW;
  }
  function y(v: number): number {
    return pad.top + (1 - (v - range[0]) / (range[1] - range[0])) * plotH;
  }

  // Indexed points, so runs keep their place on the x scale.
  const indexed = $derived(points.map((p, i) => ({ ...p, i })));
  // A line joins windows a week apart; a longer gap (windows not computed)
  // is drawn dashed, not as if the values in it were known.
  const gapMs = 8 * 24 * 3600 * 1000;
  const runs = $derived(
    versionRuns(indexed).flatMap((run) => {
      const out: (typeof indexed)[] = [];
      for (const p of run) {
        const cur = out[out.length - 1];
        const prev = cur?.[cur.length - 1];
        if (cur && prev && (times[p.i] ?? 0) - (times[prev.i] ?? 0) <= gapMs) cur.push(p);
        else out.push([p]);
      }
      return out;
    }),
  );
  const gaps = $derived(
    runs.slice(1).flatMap((run, k) => {
      const a = runs[k]?.[runs[k].length - 1];
      const b = run[0];
      return a && b && a.version === b.version ? [{ a, b }] : [];
    }),
  );
  const versions = $derived([...new Set(points.map((p) => p.version))]);

  function linePath(run: typeof indexed): string {
    return run.map((p, k) => `${k ? "L" : "M"}${x(p.i).toFixed(1)},${y(p.index).toFixed(1)}`).join("");
  }
  function bandPath(run: typeof indexed): string {
    const withCI = run.filter((p) => p.ci_low !== undefined && p.ci_high !== undefined);
    if (withCI.length < 2) return "";
    const top = withCI.map((p, k) => `${k ? "L" : "M"}${x(p.i).toFixed(1)},${y(p.ci_high ?? p.index).toFixed(1)}`);
    const bottom = [...withCI].reverse().map((p) => `L${x(p.i).toFixed(1)},${y(p.ci_low ?? p.index).toFixed(1)}`);
    return top.join("") + bottom.join("") + "Z";
  }

  // Axis labels: the last window always, the others where they fit.
  const xLabels = $derived(spacedLabels(indexed.map((p) => x(p.i)), 56).map((i) => indexed[i]!));

  let active = $state<number | null>(null);
  const shown = $derived(active === null ? null : indexed[active]);
  const last = $derived(indexed[indexed.length - 1]);

  function onMove(e: PointerEvent) {
    const svg = e.currentTarget as SVGSVGElement;
    const box = svg.getBoundingClientRect();
    active = nearest(indexed.map((p) => x(p.i)), e.clientX - box.left);
  }
  function onKey(e: KeyboardEvent) {
    if (points.length === 0) return;
    const at = active ?? points.length - 1;
    if (e.key === "ArrowLeft") active = Math.max(0, at - 1);
    else if (e.key === "ArrowRight") active = Math.min(points.length - 1, at + 1);
    else if (e.key === "Home") active = 0;
    else if (e.key === "End") active = points.length - 1;
    else if (e.key === "Escape") active = null;
    else return;
    e.preventDefault();
  }
  const tipLeft = $derived(shown ? Math.min(Math.max(x(shown.i), 90), width - 90) : 0);
</script>

<figure class="chart">
  <div class="plot" bind:clientWidth={width}>
    <!-- The crosshair only adds to the table below, which has every value;
         focus and arrows give it to keyboard readers too. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <svg
      {width}
      {height}
      viewBox="0 0 {width} {height}"
      role="img"
      aria-label="Индекс качества по окнам; значения — в таблице ниже"
      tabindex="0"
      onpointermove={onMove}
      onpointerleave={() => (active = null)}
      onkeydown={onKey}
      onfocus={() => (active = points.length - 1)}
      onblur={() => (active = null)}
    >
      {#each yTicks as t (t)}
        <line class="grid" x1={pad.left} x2={pad.left + plotW} y1={y(t)} y2={y(t)} />
        <text class="tick" x={pad.left - 8} y={y(t)} dy="0.32em" text-anchor="end">{t}</text>
      {/each}
      {#each xLabels as p (p.i)}
        <text class="tick" x={x(p.i)} y={height - 8} text-anchor="middle">{axisLabel(p.to)}</text>
      {/each}

      {#each gaps as g (g.a.i)}
        <line class="gap" x1={x(g.a.i)} y1={y(g.a.index)} x2={x(g.b.i)} y2={y(g.b.index)} />
      {/each}
      {#each runs as run, k (k)}
        <path class={["band", { old: run[0]?.version !== current }]} d={bandPath(run)} />
        <path class={["line", { old: run[0]?.version !== current }]} d={linePath(run)} />
      {/each}

      {#if shown}
        <line class="cross" x1={x(shown.i)} x2={x(shown.i)} y1={pad.top} y2={pad.top + plotH} />
      {/if}

      <!-- A dot per report; the daily points are the line between them
           (mapus#3303), a dot only under the pointer. -->
      {#each indexed as p (p.i)}
        <circle
          class={["dot", { old: p.version !== current, on: shown?.i === p.i }]}
          cx={x(p.i)}
          cy={y(p.index)}
          r={shown?.i === p.i ? 5 : p.daily ? 0 : 4}
        />
      {/each}

      {#if last}
        <text class="end" x={x(last.i) + 10} y={y(last.index)} dy="0.32em">{last.index}</text>
      {/if}
    </svg>

    {#if shown}
      <div class="tip" style:left="{tipLeft}px" role="status">
        <strong>{shown.index}</strong>
        {#if shown.ci_low !== undefined && shown.ci_high !== undefined}
          <span class="ci">90 %: {shown.ci_low}–{shown.ci_high}</span>
        {/if}
        <span>{windowLabel(shown.from, shown.to)}</span>
        {#if shown.version !== current}<span>методика {shown.version}</span>{/if}
      </div>
    {/if}
  </div>

  {#if versions.length > 1}
    <ul class="legend">
      <li><span class="key"></span>методика {current}</li>
      <li><span class="key old"></span>прежние методики</li>
    </ul>
  {/if}

  <details class="table">
    <summary>Таблицей</summary>
    <table>
      <thead>
        <tr><th scope="col">Окно</th><th scope="col">Индекс</th><th scope="col">90 %</th><th scope="col">Методика</th></tr>
      </thead>
      <tbody>
        {#each [...indexed].reverse() as p (p.i)}
          <tr>
            <td>{windowLabel(p.from, p.to)}</td>
            <td class="num">{p.index}</td>
            <td class="num">{p.ci_low !== undefined && p.ci_high !== undefined ? `${p.ci_low}–${p.ci_high}` : "—"}</td>
            <td>{p.version}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </details>
</figure>

<style>
  .chart {
    margin: 0;
    min-width: 0;
  }
  .plot {
    position: relative;
  }
  svg {
    display: block;
    overflow: visible;
    touch-action: pan-y;
  }
  svg:focus-visible {
    outline-offset: 6px;
  }
  .grid {
    stroke: var(--line-soft);
    stroke-width: 1;
  }
  .tick {
    fill: var(--ink-3);
    font-size: 12px;
  }
  .band {
    fill: var(--ink);
    fill-opacity: 0.08;
  }
  .band.old {
    fill: var(--faint);
    fill-opacity: 0.12;
  }
  .line {
    fill: none;
    stroke: var(--ink);
    stroke-width: 2;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .gap {
    stroke: var(--faint);
    stroke-width: 1.5;
    stroke-dasharray: 4 4;
  }
  .line.old {
    stroke: var(--faint);
  }
  .dot {
    fill: var(--ink);
    stroke: var(--bg);
    stroke-width: 2;
  }
  .dot.old {
    fill: var(--faint);
  }
  .cross {
    stroke: var(--line);
    stroke-width: 1;
  }
  .end {
    fill: var(--ink);
    font-size: 13px;
    font-weight: 500;
  }
  .tip {
    position: absolute;
    top: 0;
    transform: translateX(-50%);
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 150px;
    padding: 8px 12px;
    background: var(--bg);
    border: 1px solid var(--line);
    border-radius: 6px;
    color: var(--ink-3);
    font-size: 12px;
    pointer-events: none;
  }
  .tip strong {
    color: var(--ink);
    font-size: 15px;
    font-weight: 500;
  }
  .legend {
    display: flex;
    gap: 20px;
    margin: 8px 0 0;
    padding: 0;
    list-style: none;
    color: var(--ink-3);
    font-size: 12px;
  }
  .key {
    display: inline-block;
    width: 14px;
    height: 2px;
    margin-right: 6px;
    vertical-align: middle;
    background: var(--ink);
  }
  .key.old {
    background: var(--faint);
  }
  .table {
    margin-top: 12px;
    color: var(--ink-3);
    font-size: 13px;
  }
  summary {
    cursor: pointer;
    width: max-content;
  }
  summary:hover {
    color: var(--ink);
  }
  table {
    margin-top: 12px;
    border-collapse: collapse;
    color: var(--ink-2);
  }
  th {
    font-weight: 400;
    color: var(--ink-3);
    text-align: left;
  }
  th,
  td {
    padding: 6px 24px 6px 0;
    border-bottom: 1px solid var(--line-soft);
  }
  .num {
    text-align: right;
  }
</style>
