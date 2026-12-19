<script lang="ts">
  // The top bar of the workshop with its sections.
  let { section }: { section: "board" | "quality" } = $props();
  const base = "/workshop";
</script>

<header class="top">
  <a class="brand" href={base}>
    <span class="mark" aria-hidden="true">M</span>
    <span>Мастерская <b>Mapus</b></span>
  </a>
  <nav aria-label="Разделы">
    <a href={base} aria-current={section === "board" ? "page" : undefined}>Доска</a>
  </nav>
</header>

<style>
  .top {
    display: flex;
    align-items: center;
    gap: 24px;
    padding: 10px 20px;
    background: var(--brand-deep);
    color: #fff;
    flex: none;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    color: inherit;
    text-decoration: none;
    font-size: 16px;
    white-space: nowrap;
  }
  .brand b {
    font-weight: 700;
  }
  .mark {
    display: grid;
    place-items: center;
    width: 26px;
    height: 26px;
    border-radius: 6px;
    background: var(--brand);
    font-weight: 700;
    font-size: 14px;
  }
  nav {
    display: flex;
    gap: 4px;
  }
  nav a {
    color: #c9d6e4;
    text-decoration: none;
    padding: 4px 10px;
    border-radius: 6px;
    font-weight: 500;
  }
  nav a:hover {
    color: #fff;
    background: rgb(255 255 255 / 8%);
  }
  nav a[aria-current="page"] {
    color: #fff;
    background: rgb(255 255 255 / 14%);
  }
</style>
