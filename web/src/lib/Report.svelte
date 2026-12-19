<script lang="ts">
  // One quality report as written. The HTML comes rendered and cleaned by
  // an allow-list on the server (internal/quality/render.go).
  import type { ReportPage } from "./quality";

  let { name }: { name: string } = $props();

  let page = $state<ReportPage | null>(null);
  let missing = $state(false);
  let failed = $state(false);

  $effect(() => {
    const url = `/workshop/api/quality/reports/${encodeURIComponent(name)}`;
    fetch(url, { cache: "no-cache", headers: { Accept: "application/json" } })
      .then(async (resp) => {
        if (resp.status === 404) {
          missing = true;
          return;
        }
        if (!resp.ok) throw new Error(`${resp.status}`);
        page = (await resp.json()) as ReportPage;
        document.title = `${page.title} — Мастерская Mapus`;
      })
      .catch(() => {
        failed = true;
      });
  });
</script>

<main class="wrap">
  <p class="back"><a href="/workshop/quality">Все сводки</a></p>
  {#if page}
    <article class="report">
      <!-- Cleaned on the server by bluemonday; no script, style or event attribute passes. -->
      {@html page.html}
    </article>
  {:else if missing}
    <p class="note">Такой сводки нет. Список — на странице «Качество».</p>
  {:else}
    <p class="note" role="status">{failed ? "Нет связи с сервером." : "Загружаю сводку…"}</p>
  {/if}
</main>

<style>
  .wrap {
    max-width: 1760px;
    margin: 0 auto;
    padding: 0 var(--gutter) 96px;
  }
  .back {
    margin: 32px 0 0;
    font-size: 13px;
  }
  .back a {
    color: var(--ink-3);
  }
  .back a:hover {
    color: var(--ink);
  }
  .note {
    color: var(--ink-3);
  }
  .report {
    max-width: 760px;
    line-height: 1.6;
    color: var(--ink-2);
  }
  .report :global(h1) {
    margin: 24px 0 32px;
    font-size: 34px;
    font-weight: 300;
    line-height: 1.15;
    letter-spacing: -0.015em;
    color: var(--ink);
  }
  .report :global(h2) {
    margin: 48px 0 16px;
    font-size: 20px;
    font-weight: 500;
    color: var(--ink);
  }
  .report :global(h3),
  .report :global(h4) {
    margin: 32px 0 12px;
    font-size: 15px;
    font-weight: 500;
    color: var(--ink);
  }
  .report :global(p),
  .report :global(ul),
  .report :global(ol),
  .report :global(blockquote) {
    margin: 0 0 16px;
  }
  .report :global(li) {
    margin: 4px 0;
  }
  .report :global(blockquote) {
    padding-left: 16px;
    border-left: 2px solid var(--line);
    color: var(--ink-3);
  }
  .report :global(a) {
    color: var(--ink);
    text-underline-offset: 3px;
  }
  .report :global(code) {
    font-size: 0.92em;
    padding: 1px 4px;
    background: var(--line-soft);
    border-radius: 3px;
  }
  .report :global(pre) {
    overflow-x: auto;
    padding: 12px 16px;
    background: var(--line-soft);
    border-radius: 6px;
  }
  .report :global(pre code) {
    padding: 0;
    background: none;
  }
  /* Wide report tables scroll inside themselves, the page does not. */
  .report :global(table) {
    display: block;
    max-width: 100%;
    overflow-x: auto;
    margin: 0 0 24px;
    border-collapse: collapse;
    font-size: 13px;
  }
  .report :global(th) {
    font-weight: 500;
    color: var(--ink);
    text-align: left;
  }
  .report :global(th),
  .report :global(td) {
    padding: 8px 16px 8px 0;
    border-bottom: 1px solid var(--line-soft);
    vertical-align: top;
  }
  .report :global(th[align="right"]),
  .report :global(td[align="right"]) {
    text-align: right;
  }
  .report :global(th[align="center"]),
  .report :global(td[align="center"]) {
    text-align: center;
  }
  @media (max-width: 720px) {
    .report :global(h1) {
      font-size: 26px;
    }
  }
</style>
