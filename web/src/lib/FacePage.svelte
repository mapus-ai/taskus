<script lang="ts">
  // The page of the face (/production/face, menu «Лицо», #3428): the face
  // large, with hints over its features, and what each feature means. The
  // state comes as on the board: the "status" event of /events, and
  // /api/status while the stream is down.
  import { formatTime } from "./board";
  import { base } from "./base";
  import { retryDelay } from "./events";
  import { caption, mapped, missing, number, tableGroups, type FaceEvent, type Status } from "./face";
  import FaceView from "./FaceView.svelte";

  const pollMs = 30_000;
  const aliveMs = 60_000;

  let face: ReturnType<typeof FaceView> | undefined = $state();
  let status = $state<Status | null>(null);
  let failed = $state(false);
  let heardAt = 0;
  let tag = "";
  // News that comes right after the stream opens is what was missed: not news.
  let quietUntil = 0;

  const groups = $derived(tableGroups(status?.metrics ?? []));
  const news = $derived([...(status?.events ?? [])].reverse().slice(0, 5));
  const others = $derived((status?.metrics ?? []).filter((m) => !mapped.has(m.code)));
  const silent = $derived(missing(status?.metrics ?? []));

  function take(next: Status): void {
    if (status && next.version === status.version && next.at === status.at) return;
    status = next;
    face?.update(next.metrics);
  }

  async function load(): Promise<void> {
    try {
      const headers: Record<string, string> = { Accept: "application/json" };
      if (tag) headers["If-None-Match"] = tag;
      const resp = await fetch(`${base}/api/status`, { cache: "no-cache", headers });
      if (resp.status === 304 || resp.status === 503) return;
      if (!resp.ok) throw new Error(`${resp.status}`);
      tag = resp.headers.get("ETag") ?? "";
      take((await resp.json()) as Status);
      failed = false;
    } catch {
      failed = true;
    }
  }

  function listen(): () => void {
    if (typeof EventSource !== "function") return () => {};
    let source: EventSource | null = null;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let refusals = 0;
    const heard = () => {
      heardAt = Date.now();
      refusals = 0;
      failed = false;
    };
    const open = () => {
      source = new EventSource(`${base}/events`);
      source.addEventListener("open", () => {
        quietUntil = Date.now() + 3_000;
      });
      source.addEventListener("ping", heard);
      source.addEventListener("snapshot", heard);
      source.addEventListener("status", (e) => {
        heard();
        take(JSON.parse((e as MessageEvent<string>).data) as Status);
      });
      source.addEventListener("face.event", (e) => {
        heard();
        if (Date.now() >= quietUntil) face?.react(JSON.parse((e as MessageEvent<string>).data) as FaceEvent);
      });
      source.onerror = () => {
        heardAt = 0;
        if (source?.readyState === EventSource.CLOSED) {
          source = null;
          refusals += 1;
          retry = setTimeout(open, retryDelay(refusals));
        }
      };
    };
    open();
    return () => {
      clearTimeout(retry);
      source?.close();
    };
  }

  $effect(() => {
    void load();
    const unlisten = listen();
    const timer = setInterval(() => {
      if (document.visibilityState === "visible" && !(heardAt > 0 && Date.now() - heardAt < aliveMs)) void load();
    }, pollMs);
    return () => {
      unlisten();
      clearInterval(timer);
    };
  });
</script>

<svelte:head>
  <meta name="robots" content="noindex" />
</svelte:head>

<main class="wrap">
  <div class="intro">
    <h1>Лицо</h1>
    <p class="lead">
      <a href="https://ru.wikipedia.org/wiki/Лица_Чернова">Лица Чернова</a> позволяют быстро оценить состояние
      производственного процесса одним взглядом: каждая черта повторяет выбранную метрику состояния. Метод
      предложил статистик Герман Чернов в 1973 году.
    </p>
    <p class="lead">
      Метод основан на особенностях человеческого восприятия: люди обладают исключительно развитой способностью
      распознавать лица и замечать даже небольшие различия между ними. Благодаря этому множество числовых
      характеристик превращается в легко воспринимаемые визуальные образы.
    </p>
  </div>

  <div class="body">
    <figure>
      <FaceView bind:this={face} big />
      <figcaption>
        {caption}
        {#if status}<span class="when">состояние на {formatTime(status.at)}</span>{/if}
        {#if silent.length > 0}<span class="warn" role="status">нет данных: {silent.join(", ")}</span>{/if}
        {#if failed}<span class="warn" role="status">нет связи с сервером</span>{/if}
      </figcaption>
    </figure>

    <section aria-labelledby="what">
      <h2 id="what">Что значат черты</h2>
      <table>
        <thead>
          <tr><th scope="col" class="mark" aria-label="Оценка"></th><th scope="col">Черта</th><th scope="col">Число</th><th scope="col">Сейчас</th></tr>
        </thead>
        {#each groups as group (group.title)}
          <tbody>
            <tr><th scope="rowgroup" colspan="4" class="group">{group.title}</th></tr>
            {#each group.rows as row (row.key)}
              <tr>
                <td class="mark">
                  <span class={["dot", row.level]} role="img" aria-label={row.hint || undefined} title={row.hint || undefined}></span>
                </td>
                <td>{row.meaning}</td>
                <td>{row.label}</td>
                <td class="num">{row.value}</td>
              </tr>
            {/each}
          </tbody>
        {/each}
      </table>
      {#if others.length > 0}
        <p class="note">
          Ещё на доске: {#each others as m, i (m.code)}{i > 0 ? ", " : ""}{m.label.toLowerCase()} — {number(m)}{/each}.
        </p>
      {/if}

      {#if news.length > 0}
        <h2>Недавние события</h2>
        <ul class="news">
          {#each news as e, i (i)}
            <li><span class="when">{formatTime(e.at ?? "")}</span> {e.label ?? e.kind}</li>
          {/each}
        </ul>
      {/if}

      <h2>Как это устроено</h2>
      <p>
        Чем лучше обстоят дела, тем веселее и опрятней выглядит Леонид. Наоборот, чем больше нерешённых проблем и
        открытых задач, тем более заметна его усталость. Леонид не любит внезапные «влёты», поэтому срочные задачи
        и ошибки на сайте пугают его, а когда в работе слишком много задач, он хмурится. Просматривая длинную очередь
        задач, он машинально взъерошивает причёску.
      </p>
      <p>
        Леонид забывает бриться и стричься, пока не организует с админом Константином выпуск релиза. Из-за багов
        руководитель разработки испытывает стресс, который неизменно приводит к высыпаниям на лице, а от медленных
        страниц (P99) оно расплывается вширь.
      </p>
      <p>
        Когда готовые задачи копятся в ожидании выкладки, Леонид надевает очки и изучает их список. Если их становится
        слишком много, он старается раствориться и надевает тёмные.
      </p>
      <p>
        Также Леонид реагирует на отдельные события в реальном времени. По сменяющемуся выражению лица можно легко
        понять оценку, которую он им даёт.
      </p>
    </section>
  </div>
</main>

<style>
  .wrap {
    max-width: 1760px;
    margin: 0 auto;
    padding: 0 var(--gutter) 96px;
  }
  .intro {
    padding: 44px 0 32px;
    max-width: 760px;
  }
  h1 {
    margin: 0 0 16px;
    font-size: 34px;
    font-weight: 300;
    line-height: 1.1;
    letter-spacing: -0.015em;
  }
  h2 {
    margin: 40px 0 12px;
    font-size: 20px;
    font-weight: 400;
  }
  h2:first-child {
    margin-top: 0;
  }
  /* Links in the text as in site.css of mapus: ink, a thin underline. */
  a {
    color: var(--ink);
    text-decoration: underline;
    text-decoration-thickness: 1px;
    text-underline-offset: 3px;
  }
  a:hover {
    text-decoration-thickness: 2px;
  }
  .lead {
    margin: 0;
    color: var(--ink-2);
  }
  .lead + .lead {
    margin-top: 12px;
  }
  .body {
    display: grid;
    grid-template-columns: 240px minmax(0, 760px);
    gap: 48px;
    align-items: start;
  }
  figure {
    margin: 0;
    position: sticky;
    top: 24px;
  }
  figcaption {
    display: flex;
    flex-direction: column;
    gap: 2px;
    margin-top: 16px;
    text-align: center;
    color: var(--ink-2);
  }
  .when {
    color: var(--ink-3);
    font-size: 13px;
  }
  .warn {
    color: var(--alert);
    font-size: 13px;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  th,
  td {
    padding: 8px 12px 8px 0;
    border-bottom: 1px solid var(--line, rgba(0, 0, 0, 0.08));
    text-align: left;
    vertical-align: baseline;
  }
  th {
    color: var(--ink-3);
    font-weight: 400;
    font-size: 13px;
  }
  /* The kind of the numbers below: more air above than between the rows. */
  .group {
    padding-top: 24px;
    color: var(--ink);
    font-size: inherit;
    font-weight: 500;
  }
  .num {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  /* The level of a number: a small dot at the start of the row, centred in
     a column without a heading, its colour the level, the level and
     thresholds in its hint. Colour only where it means something (plan
     3309): «плохо» is --alert, the others muted to match it. */
  th.mark,
  td.mark {
    width: 24px;
    padding-right: 0;
    text-align: center;
  }
  .dot {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 50%;
    vertical-align: 1px;
    cursor: help;
  }
  /* No level yet: no dot, the column stays. */
  .dot:not(.ok, .warn, .crit) {
    visibility: hidden;
  }
  .dot.ok {
    background: #7a9e84;
  }
  .dot.warn {
    background: #c89b4f;
  }
  .dot.crit {
    background: var(--alert);
  }
  .note {
    color: var(--ink-3);
  }
  .news {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .news li {
    padding: 4px 0;
  }
  p {
    max-width: 68ch;
  }
  @media (max-width: 900px) {
    .body {
      grid-template-columns: minmax(0, 1fr);
      gap: 32px;
    }
    figure {
      position: static;
      max-width: 220px;
      margin: 0 auto;
    }
  }
</style>
