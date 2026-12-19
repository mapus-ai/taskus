<script lang="ts">
  // The workshop is a few pages under /workshop; links between them are
  // plain links, the server answers each path with this page.
  import Board from "./lib/Board.svelte";
  import Header from "./lib/Header.svelte";
  import Quality from "./lib/Quality.svelte";
  import Report from "./lib/Report.svelte";
  import { route } from "./lib/quality";

  const at = route(location.pathname);
  document.title = at.page === "board" ? "Доска — Мастерская Mapus" : "Качество — Мастерская Mapus";
</script>

<Header section={at.page === "board" ? "board" : "quality"} />
{#if at.page === "board"}
  <Board />
{:else if at.page === "quality"}
  <Quality />
{:else}
  <Report name={at.name} />
{/if}
