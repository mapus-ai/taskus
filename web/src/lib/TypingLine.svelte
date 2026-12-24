<script lang="ts" module>
  export interface Line {
    id: string;
    text: string;
  }
</script>

<script lang="ts">
  import { tick } from "svelte";
  import { instant } from "./motion";
  import { betweenMs, caretLeadMs, holdMs, keepSent, planLine, putWhole, speedup } from "./typing";

  // `onsent` is told when a line is down: the card may take its place then.
  let { onsent }: { onsent: (id: string) => void } = $props();

  let sent = $state<{ key: number; text: string }[]>([]);
  let live = $state("");
  let typingNow = $state(false);
  // The caret is there only from caretLeadMs before a line to its last key.
  let caret = $state(false);
  let announced = $state("");
  let stack: HTMLDivElement | undefined = $state();
  let liveLine: HTMLParagraphElement | undefined = $state();

  const queue: Line[] = [];
  let running = false;
  let gone = false;
  let lastKey = 0;

  // A hidden tab, a catch-up and a request for less motion get whole lines at
  // once.
  const still = () => gone || instant();

  // Ends the pause the line is in; nothing while it is not in one.
  let wake = () => {};
  const wait = (ms: number) =>
    new Promise<void>((resolve) => {
      const timer = setTimeout(resolve, ms);
      wake = () => {
        clearTimeout(timer);
        resolve();
      };
    });
  const between = (min: number, max: number) => min + Math.random() * (max - min);

  // New lines go to the end of the queue; the queue is worked one line at a
  // time, faster as it grows.
  export function enqueue(lines: Line[]): void {
    queue.push(...lines);
    if (!running) void run();
  }

  // The page is back in view: the lines left from before go down whole, now,
  // not after the pause the typing stopped in.
  export function settle(): void {
    wake();
  }

  async function run(): Promise<void> {
    running = true;
    try {
      while (queue.length > 0 && !gone) {
        for (let n = putWhole(queue.length); n > 0; n--) await put(queue.shift()!, false);
        const line = queue.shift()!;
        if (still()) {
          await put(line, false);
          continue;
        }
        const factor = speedup(queue.length + 1);
        // The lead counts from the caret on screen: the board may be
        // re-drawing in the same moment.
        caret = true;
        await tick();
        await wait(caretLeadMs);
        const chars: string[] = [];
        const steps = planLine(line.text, Math.random).steps;
        for (const [i, step] of steps.entries()) {
          if (still()) break;
          // A real caret holds solid while keys move and blinks again when
          // the hand stops.
          typingNow = true;
          if ("back" in step) chars.pop();
          else chars.push(step.ch);
          live = chars.join("");
          // The last key is down: the caret goes at once.
          if (i === steps.length - 1) caret = false;
          await wait(step.delay / factor);
          if (step.delay > 200) typingNow = false;
        }
        typingNow = false;
        caret = false;
        if (!still()) await wait(between(...holdMs) / factor);
        await put(line, !still());
        if (queue.length > 0 && !still()) await wait((betweenMs * between(0.8, 1.2)) / factor);
      }
    } finally {
      running = false;
      typingNow = false;
      caret = false;
    }
  }

  // The line goes up into the typed ones; the stack is dropped by the
  // distance the text moved and released, which reads as a scroll.
  async function put(line: Line, move: boolean): Promise<void> {
    const from = liveLine?.getBoundingClientRect().top ?? 0;
    lastKey++;
    sent = [...sent, { key: lastKey, text: line.text }].slice(-keepSent);
    live = "";
    announced = line.text;
    onsent(line.id);
    if (!move || !stack) return;
    await tick();
    const landed = stack.querySelector<HTMLElement>(`[data-key="${lastKey}"]`);
    if (!landed) return;
    const shift = from - landed.getBoundingClientRect().top;
    stack.animate([{ transform: `translateY(${shift}px)` }, { transform: "translateY(0)" }], {
      duration: 450,
      easing: "cubic-bezier(0.22, 0.61, 0.36, 1)",
    });
  }

  $effect(() => () => {
    gone = true;
  });
</script>

<div class={["typing", { busy: typingNow }]}>
  <div class="window" aria-hidden="true">
    <div class="stack" bind:this={stack}>
      {#each sent as line (line.key)}
        <p class="sent" data-key={line.key}>{line.text}</p>
      {/each}
      <p class="live" bind:this={liveLine}>{live}{#if caret}<span class="caret"></span>{/if}</p>
    </div>
  </div>
  <p class="announce" aria-live="polite">{announced}</p>
</div>

<style>
  .typing {
    margin: 0 0 36px;
  }
  /* Two rows (the owner, 20.12.2026): the last typed line above the live one.
     The stack stands on the floor and grows upward past the top edge, so the
     live line is always the one at the bottom whatever wraps above it. */
  .window {
    position: relative;
    height: 3em;
    overflow: hidden;
    font-size: 15px;
    line-height: 1.5;
  }
  .stack {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
  }
  p {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .live {
    color: var(--ink);
  }
  /* Typed lines fade with distance from the live one. A typed line keeps one
     row: wrapped, only its tail would show above the caret on a phone, and
     the number with the start of the title is what tells the task. */
  .sent {
    color: var(--ink-2);
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .sent:nth-last-child(3) {
    opacity: 0.55;
  }
  .sent:nth-last-child(4) {
    opacity: 0.25;
  }
  .sent:nth-last-child(n + 5) {
    opacity: 0;
  }
  .caret {
    display: inline-block;
    width: 2px;
    height: 1.15em;
    margin-left: 1px;
    vertical-align: -0.2em;
    background: #000;
    animation: blink 1.06s steps(1) infinite;
  }
  .busy .caret {
    animation: none;
  }
  @keyframes blink {
    0%,
    49% {
      opacity: 1;
    }
    50%,
    100% {
      opacity: 0;
    }
  }
  /* Less motion: the caret stands still, lines come whole. */
  @media (prefers-reduced-motion: reduce) {
    .caret {
      animation: none;
    }
  }
  .announce {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  @media (max-width: 720px) {
    .typing {
      margin-bottom: 24px;
    }
    .window {
      font-size: 14px;
    }
  }
</style>
