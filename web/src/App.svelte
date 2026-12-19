<script lang="ts">
  import Board from "./lib/Board.svelte";
  import Header from "./lib/Header.svelte";
</script>

<div class="shell">
  <Header section="board" />
  <Board />
</div>

<style>
  .shell {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
</style>
