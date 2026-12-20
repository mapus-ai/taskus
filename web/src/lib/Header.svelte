<script lang="ts">
  // The bar of the Mapus pages (mapus#3312): the same sections as
  // templates/includes/site_bar.html of mapus, the styles only in its
  // static/css/site.css (`.site-bar*`, `.site-subbar*`). The sections are
  // data (menu.ts); here «Производство» is the active one, so it is a plain
  // current link and its pages are the second row under the bar (variant М1
  // of the plan, mapus todo/plans/3309-redesign.md); an inactive section with
  // pages lists them on hover and focus, without its own link. No sign-in
  // here: taskus has no users.
  import { base } from "./base";
  import { currentSection, dropdown, secondRow, sections } from "./menu";
  // The full logo of Mapus (static/images/logo-ink.png of mapus), a copy:
  // Vite fingerprints it under <base>/assets/.
  import logo from "../logo-ink.png";

  // section is the page of App.svelte: a page key of the active section.
  let { section }: { section: string } = $props();
  const all = sections(base);
  // Each top item with its drop-down (empty: a plain link).
  const items = all.map((s) => ({ ...s, sub: dropdown(s, currentSection) }));
  const row = secondRow(all, currentSection);
  const rowLabel = all.find((s) => s.key === currentSection)?.label;
</script>

<header class="site-bar">
  <div class="site-wrap site-bar-row">
    <a class="site-bar-brand" href="/" aria-label="Mapus — на главную">
      <img class="site-bar-logo" src={logo} alt="" width="94" height="30" decoding="async" />
    </a>
    <nav class="site-bar-nav" aria-label="Разделы сайта">
      <ul class="site-bar-menu">
        {#each items as s (s.key)}
          {#if s.sub.length}
            <li class="site-bar-has-sub">
              <a href={s.href}>{s.label}<span class="site-bar-caret" aria-hidden="true"></span></a>
              <ul class="site-bar-sub" aria-label={s.label}>
                {#each s.sub as page (page.href)}
                  <li><a href={page.href}>{page.label}</a></li>
                {/each}
              </ul>
            </li>
          {:else}
            <li><a href={s.href} aria-current={s.key === currentSection ? "page" : undefined}>{s.label}</a></li>
          {/if}
        {/each}
      </ul>
    </nav>
  </div>
</header>
<nav class="site-subbar" aria-label={rowLabel}>
  <div class="site-wrap site-subbar-row">
    {#each row as page (page.href)}
      <a href={page.href} aria-current={section === page.key ? "page" : undefined}>{page.label}</a>
    {/each}
  </div>
</nav>
