<script lang="ts">
  // The bar of the Mapus pages (mapus#3312): the same items as
  // templates/includes/site_bar.html of mapus, the styles only in its
  // static/css/site.css (`.site-bar*`, `.site-subbar*`). Here «Производство»
  // is the current item, and its pages are a second row under the bar
  // (variant М1 of the plan, mapus todo/plans/3309-redesign.md) instead of
  // the drop-down the other pages have. No sign-in here: taskus has no users.
  import { base } from "./base";
  // The full logo of Mapus (static/images/logo-ink.png of mapus), a copy:
  // Vite fingerprints it under <base>/assets/.
  import logo from "../logo-ink.png";

  let { section }: { section: "board" | "quality" } = $props();
</script>

<header class="site-bar">
  <div class="site-wrap site-bar-row">
    <a class="site-bar-brand" href="/" aria-label="Mapus — на главную">
      <img class="site-bar-logo" src={logo} alt="" width="94" height="30" decoding="async" />
    </a>
    <nav class="site-bar-nav" aria-label="Разделы сайта">
      <ul class="site-bar-menu">
        <li><a href="/">Главная</a></li>
        <li><a href={base} aria-current="page">Производство</a></li>
        <li><a href="/plans#plans-features-title">Возможности</a></li>
      </ul>
    </nav>
  </div>
</header>
<nav class="site-subbar" aria-label="Производство">
  <div class="site-wrap site-subbar-row">
    <a href={base} aria-current={section === "board" ? "page" : undefined}>Доска</a>
    <a href="{base}/quality" aria-current={section === "quality" ? "page" : undefined}>Качество</a>
  </div>
</nav>
