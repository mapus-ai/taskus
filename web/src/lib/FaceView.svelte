<script lang="ts">
  // One Chernoff face (face.ts). The parent hands it states and events:
  // `update(metrics)` moves it to a new state, `react(event)` plays a short
  // reaction through the component's anti-flap damper.
  import { Face } from "chernoff-faces";
  import { faceOptions, known, missing, type FaceEvent, type Metric } from "./face";
  import { lessMotion } from "./motion";

  let { big = false }: { big?: boolean } = $props();

  let host: HTMLDivElement | undefined = $state();
  let face: Face | null = null;
  // What came before the face was mounted.
  let early: Metric[] | null = null;
  // Numbers the face knows nothing of now: it is faded, not calm.
  let silent = $state<string[]>([]);

  $effect(() => {
    if (!host) return;
    const f = new Face(faceOptions(lessMotion())).mount(host);
    face = f;
    if (early) f.update(known(early));
    return () => {
      f.destroy();
      face = null;
    };
  });

  export function update(metrics: Metric[]): void {
    early = metrics;
    silent = missing(metrics);
    face?.update(known(metrics));
  }

  export function react(event: FaceEvent): void {
    face?.react(event);
  }
</script>

<div
  class={["face", { big, faded: silent.length > 0 }]}
  title={silent.length > 0 ? `Нет данных: ${silent.join(", ")}` : undefined}
  bind:this={host}
></div>

<style>
  .face {
    width: 100%;
    aspect-ratio: 6 / 7; /* the view of the component, 120 × 140 */
    color: var(--ink);
    transition: opacity 0.6s;
  }
  .faded {
    opacity: 0.35;
  }
  @media (prefers-reduced-motion: reduce) {
    .face {
      transition: none;
    }
  }
</style>
