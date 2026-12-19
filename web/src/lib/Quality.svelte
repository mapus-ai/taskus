<script lang="ts">
  // The quality of the service: the index of the latest report with its
  // interval and change, its trend, the components, and all reports.
  import { formatCount } from "./board";
  import IndexChart from "./IndexChart.svelte";
  import { plural } from "./plural";
  import Sparkline from "./Sparkline.svelte";
  import {
    dayLabel,
    formatDecimal,
    formatDelta,
    niceRange,
    windowLabel,
    type QualitySnapshot,
  } from "./quality";

  const url = "/workshop/api/quality";
  // Reports come once a day; a long-open page asks now and then.
  const pollMs = 10 * 60 * 1000;

  let snapshot = $state<QualitySnapshot | null>(null);
  let failed = $state(false);

  async function load(): Promise<void> {
    try {
      const resp = await fetch(url, { cache: "no-cache", headers: { Accept: "application/json" } });
      if (resp.status === 503) return;
      if (!resp.ok) throw new Error(`${resp.status}`);
      snapshot = (await resp.json()) as QualitySnapshot;
      failed = false;
    } catch {
      failed = true;
    }
  }

  $effect(() => {
    void load();
    const timer = setInterval(() => {
      if (document.visibilityState === "visible") void load();
    }, pollMs);
    return () => clearInterval(timer);
  });

  const latest = $derived(snapshot?.latest ?? null);
  const block = $derived(latest?.block ?? null);
  const series = $derived(snapshot?.series ?? []);
  const days = $derived(series.map((p) => p.to));
  // One range for every component trend, so the rows compare.
  const scoreRange = $derived(
    niceRange(
      series.flatMap((p) => p.scores.filter((s): s is number => s !== null)),
      0.1,
      0,
      1,
    ),
  );
  const reportHref = (name: string) => `/workshop/quality/${encodeURIComponent(name)}`;
</script>

<main class="wrap">
  <div class="intro">
    <h1>Качество</h1>
    {#if block}
      <p class="meta">
        Сводка за {windowLabel(block.from, block.to)}, методика {block.version}, расчёт {dayLabel(block.computed)}
      </p>
    {/if}
  </div>

  {#if !snapshot}
    <p class="note" role="status">{failed ? "Нет связи с сервером, пробую ещё раз…" : "Загружаю сводки…"}</p>
  {:else if !latest || !block}
    <p class="note">Сводок с посчитанным индексом пока нет.</p>
  {:else}
    <section class="head" aria-label="Индекс качества">
      <div class="figure">
        {#if block.index !== null}
          <p class="value">{block.index}</p>
          <p class="sub">
            индекс из 100{#if block.ci_low !== undefined && block.ci_high !== undefined}, 90 %: {block.ci_low}–{block.ci_high}{/if}
          </p>
          {#if latest.delta !== undefined && latest.previous}
            <p class="sub">
              {formatDelta(latest.delta)} к прошлой сводке ({latest.previous.index ?? "—"})
            </p>
          {/if}
        {:else}
          <p class="value small">не считается</p>
          <p class="sub">{block.not_computed}</p>
        {/if}
        <p class="sub">
          {formatCount(block.sagas)}
          {plural(block.sagas, "сага", "саги", "саг")} людей за {block.days} дней
        </p>
      </div>
      {#if series.length > 1}
        <IndexChart points={series} current={block.version} />
      {/if}
    </section>

    <section class="parts" aria-labelledby="parts-title">
      <h2 id="parts-title">Из чего складывается индекс</h2>
      <div class="scroll">
        <table>
          <thead>
            <tr>
              <th scope="col">Компонент</th>
              <th scope="col" class="num">Вес</th>
              <th scope="col">Балл</th>
              {#if series.length > 1}<th scope="col" class="wide">По окнам</th>{/if}
              <th scope="col" class="num wide">Сырое</th>
              <th scope="col" class="num wide">Учтено саг</th>
            </tr>
          </thead>
          <tbody>
            {#each block.components as c, k (c.code)}
              <tr>
                <th scope="row">
                  <span class="code">{c.code}</span>
                  {c.title}
                </th>
                <td class="num">{c.weight}</td>
                <td>
                  <span class="score">
                    <span class="bar"><span class={["fill", { failed: c.failed }]} style:width="{(c.score ?? 0) * 100}%"></span></span>
                    <span class="num">{formatDecimal(c.score, 2)}</span>
                    {#if c.failed}<span class="failed-note">ниже порога</span>{/if}
                  </span>
                </td>
                {#if series.length > 1}
                  <td class="wide">
                    <Sparkline
                      values={series.map((p) => p.scores[k] ?? null)}
                      {days}
                      range={scoreRange}
                      label="{c.code}: балл по окнам от {formatDecimal(series[0]?.scores[k] ?? null, 2)} до {formatDecimal(series[series.length - 1]?.scores[k] ?? null, 2)}"
                    />
                  </td>
                {/if}
                <td class="num wide">{formatDecimal(c.raw)}</td>
                <td class="num wide">{formatCount(c.counted)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      <p class="foot">
        Балл компонента от 0 до 1, индекс — их сумма с весами.
        {#if series.length > 1}<span class="wide">Тренды на одной шкале {formatDecimal(scoreRange[0], 1)}–{formatDecimal(scoreRange[1], 1)}.</span>{/if}
      </p>
    </section>

    <section class="reports" aria-labelledby="reports-title">
      <h2 id="reports-title">Сводки</h2>
      <ul>
        {#each snapshot.reports as r (r.name)}
          <li>
            <a href={reportHref(r.name)}>
              <span class="when">{windowLabel(r.from, r.to)}</span>
              <span class="idx">{r.index ?? "—"}</span>
              <span class="ver">{r.version}</span>
            </a>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
</main>

<style>
  /* The edge of the header and the board; the text keeps a readable width. */
  .wrap {
    max-width: 1760px;
    margin: 0 auto;
    padding: 0 var(--gutter) 96px;
  }
  .wrap > :global(*) {
    max-width: 1120px;
  }
  .intro {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 12px 48px;
    padding: 44px 0 40px;
  }
  h1 {
    margin: 0;
    font-size: 34px;
    font-weight: 300;
    line-height: 1.1;
    letter-spacing: -0.015em;
  }
  .meta,
  .note {
    margin: 0;
    color: var(--ink-3);
  }
  .head {
    display: grid;
    grid-template-columns: 240px minmax(0, 1fr);
    gap: 48px;
    align-items: start;
    padding-bottom: 56px;
  }
  .figure p {
    margin: 0;
  }
  .value {
    font-size: 72px;
    font-weight: 300;
    line-height: 1;
    letter-spacing: -0.02em;
    font-variant-numeric: proportional-nums;
    margin-bottom: 12px !important;
  }
  .value.small {
    font-size: 34px;
  }
  .sub {
    color: var(--ink-3);
    margin-top: 4px !important;
  }
  h2 {
    margin: 0 0 20px;
    font-size: 15px;
    font-weight: 500;
  }
  .parts {
    padding: 40px 0 0;
    border-top: 1px solid var(--line-soft);
  }
  .scroll {
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  thead th {
    color: var(--ink-3);
    font-weight: 400;
    font-size: 13px;
    text-align: left;
    padding: 0 20px 10px 0;
  }
  tbody th,
  tbody td {
    padding: 12px 20px 12px 0;
    border-top: 1px solid var(--line-soft);
    text-align: left;
    vertical-align: middle;
    white-space: nowrap;
  }
  tbody th {
    font-weight: 400;
    white-space: normal;
    min-width: 220px;
  }
  .code {
    display: inline-block;
    width: 28px;
    color: var(--ink-3);
  }
  .num {
    text-align: right !important;
  }
  .score {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .bar {
    display: block;
    width: 120px;
    height: 3px;
    background: var(--bar);
    border-radius: 2px;
    overflow: hidden;
  }
  .fill {
    display: block;
    height: 100%;
    background: var(--bar-fill);
  }
  .fill.failed {
    background: var(--alert);
  }
  .failed-note {
    color: var(--alert);
    font-size: 12px;
  }
  .foot {
    margin: 16px 0 0;
    color: var(--ink-3);
    font-size: 13px;
  }
  .reports {
    margin-top: 56px;
    padding-top: 40px;
    border-top: 1px solid var(--line-soft);
  }
  .reports ul {
    margin: 0;
    padding: 0;
    list-style: none;
    max-width: 520px;
  }
  .reports a {
    display: grid;
    grid-template-columns: 1fr 48px 32px;
    gap: 16px;
    padding: 10px 0;
    border-top: 1px solid var(--line-soft);
    color: var(--ink);
    text-decoration: none;
  }
  .reports a:hover .when {
    text-decoration: underline;
    text-underline-offset: 3px;
  }
  .idx {
    text-align: right;
    font-weight: 500;
  }
  .ver {
    color: var(--ink-3);
  }
  @media (max-width: 860px) {
    .head {
      grid-template-columns: 1fr;
      gap: 28px;
    }
  }
  @media (max-width: 720px) {
    .intro {
      padding: 28px 0 24px;
      gap: 8px;
    }
    h1 {
      font-size: 28px;
    }
    .value {
      font-size: 56px;
    }
    /* On a phone: the component, its weight and its score; the rest is in
       the report. */
    .wide {
      display: none;
    }
    .bar {
      display: none;
    }
  }
</style>
