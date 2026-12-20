<script lang="ts">
  // The top bar of the production section with its pages.
  import { base } from "./base";

  let { section }: { section: "board" | "quality" } = $props();
</script>

<header class="top">
  <div class="wrap">
    <div class="brand">
      <!-- The mark of Mapus (static/images/mapus-circle.svg of mapus): the
           letter is an outline, so it does not depend on the fonts. -->
      <a class="mark" href="/" aria-label="Mapus — на главную">
        <svg viewBox="0 0 142 142" aria-hidden="true" focusable="false">
          <circle cx="71" cy="71" r="67" fill="none" stroke="currentColor" stroke-width="8" />
          <path
            fill="currentColor"
            transform="rotate(-15 67 56) translate(67 104) scale(2)"
            d="M0.23 -11.28 9.22 -33.11H22.69V-32.2H21.62Q20.15 -32.2 19.27 -31.69Q18.66 -31.35 18.3 -30.54Q18.03 -29.96 18.03 -27.49V-5.66Q18.03 -3.12 18.3 -2.49Q18.57 -1.86 19.4 -1.38Q20.23 -0.9 21.62 -0.9H22.69V0H5.41V-0.9H6.48Q7.95 -0.9 8.83 -1.42Q9.44 -1.76 9.8 -2.59Q10.07 -3.17 10.07 -5.66V-30.2L-2.62 0H-3.21L-16.1 -29.98V-6.67Q-16.1 -4.22 -15.98 -3.66Q-15.66 -2.44 -14.6 -1.67Q-13.54 -0.9 -11.27 -0.9V0H-22.6V-0.9H-22.25Q-21.15 -0.88 -20.2 -1.26Q-19.25 -1.64 -18.76 -2.27Q-18.27 -2.91 -18.01 -4.05Q-17.96 -4.32 -17.96 -6.54V-27.49Q-17.96 -30 -18.23 -30.63Q-18.49 -31.25 -19.32 -31.73Q-20.15 -32.2 -21.55 -32.2H-22.6V-33.11H-9.07Z"
          />
        </svg>
      </a>
      <a class="name" href={base}>Производство</a>
    </div>
    <nav aria-label="Разделы">
      <a href={base} aria-current={section === "board" ? "page" : undefined}>Доска</a>
      <a href="{base}/quality" aria-current={section === "quality" ? "page" : undefined}>Качество</a>
    </nav>
  </div>
</header>

<style>
  .top {
    border-bottom: 1px solid var(--line-soft);
  }
  .wrap {
    display: flex;
    align-items: center;
    gap: 40px;
    height: 64px;
    max-width: 1760px;
    margin: 0 auto;
    padding: 0 var(--gutter);
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .mark {
    display: block;
    width: 26px;
    height: 26px;
    color: var(--ink);
    border-radius: 50%;
  }
  .mark svg {
    display: block;
    width: 100%;
    height: 100%;
  }
  .mark:hover {
    color: var(--ink-2);
  }
  .name {
    color: var(--ink);
    text-decoration: none;
    font-size: 15px;
    font-weight: 500;
    white-space: nowrap;
  }
  nav {
    display: flex;
    gap: 28px;
    align-self: stretch;
  }
  nav a {
    display: flex;
    align-items: center;
    color: var(--ink-3);
    text-decoration: none;
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
  }
  nav a:hover {
    color: var(--ink);
  }
  nav a[aria-current="page"] {
    color: var(--ink);
    border-bottom-color: var(--ink);
  }
  @media (max-width: 720px) {
    .wrap {
      gap: 24px;
    }
  }
</style>
