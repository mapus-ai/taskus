<script lang="ts">
  // The top bar of the workshop with its sections.
  let { section }: { section: "board" | "quality" } = $props();
  const base = "/workshop";
</script>

<header class="top">
  <div class="wrap">
    <a class="brand" href={base}>Мастерская <span>Mapus</span></a>
    <nav aria-label="Разделы">
      <a href={base} aria-current={section === "board" ? "page" : undefined}>Доска</a>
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
    color: var(--ink);
    text-decoration: none;
    font-size: 15px;
    font-weight: 500;
    white-space: nowrap;
  }
  .brand span {
    color: var(--ink-3);
    font-weight: 400;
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
