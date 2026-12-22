<script lang="ts">
  // One Chernoff face (face.ts). The parent hands it states and events:
  // `update(metrics)` moves it to a new state, `react(event)` plays a short
  // reaction through the component's anti-flap damper.
  import { Face } from "chernoff-faces";
  import { faceOptions, known, type FaceEvent, type Metric } from "./face";
  import { lessMotion } from "./motion";

  let { big = false }: { big?: boolean } = $props();

  let host: HTMLDivElement | undefined = $state();
  let face: Face | null = null;
  // What came before the face was mounted.
  let early: Metric[] | null = null;

  $effect(() => {
    if (!host) return;
    const f = new Face(faceOptions(lessMotion(), big)).mount(host);
    face = f;
    if (early) f.update(known(early));
    return () => {
      f.destroy();
      face = null;
    };
  });

  export function update(metrics: Metric[]): void {
    early = metrics;
    face?.update(known(metrics));
  }

  export function react(event: FaceEvent): void {
    face?.react(event);
  }
</script>

<div class={["face", { big }]} bind:this={host}></div>

<style>
  .face {
    width: 100%;
    aspect-ratio: 6 / 7; /* the view of the component, 120 × 140 */
    color: var(--ink);
  }
</style>
