<script lang="ts">
  // The production section is a few pages under /production; links between them are
  // plain links, the server answers each path with this page.
  import Board from "./lib/Board.svelte";
  import FacePage from "./lib/FacePage.svelte";
  import Header from "./lib/Header.svelte";
  import Quality from "./lib/Quality.svelte";
  import { route } from "./lib/quality";

  const at = route(location.pathname);
  const titles = { board: "Задачи", quality: "Качество", face: "Лицо" } as const;
  document.title = `${titles[at]} — Производство Mapus`;
</script>

<Header section={at} />
{#if at === "board"}
  <Board />
{:else if at === "face"}
  <FacePage />
{:else}
  <Quality />
{/if}
