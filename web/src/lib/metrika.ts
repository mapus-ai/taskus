// Yandex Metrika counter of Mapus on the production pages (mapus-ai/mapus#3350).
//
// The same counter and options as Mapus (`templates/includes/yandex_metrika.tpl`
// there), as a module of the build: the CSP allows no inline scripts. Webvisor
// is off: the owner turned it off on 20.12.2026.
//
// Loading is deferred, as on Mapus: `tag.js` is fetched after `load`, when the
// browser is idle (at most 2 s later), so it does not compete with the page.
// Calls made before that are queued (`ym.a`) and sent once `tag.js` arrives.
//
// Every page of the section is a full page load (links between «Задачи» and
// «Качество» are plain links, App.svelte), so `init` counts each view; a
// separate `hit` would count it twice.

export const COUNTER_ID = 110699818;
export const TAG_URL = `https://mc.yandex.ru/metrika/tag.js?id=${COUNTER_ID}`;

export const INIT_OPTIONS = {
  ssr: true,
  webvisor: false,
  clickmap: true,
  ecommerce: "dataLayer",
  accurateTrackBounce: true,
  trackLinks: true,
} as const;

type Ym = ((...args: unknown[]) => void) & { a?: unknown[][]; l?: number };

export interface MetrikaEnv {
  document: Document;
  addEventListener(type: "load", listener: () => void): void;
  requestIdleCallback?: (cb: () => void, opts: { timeout: number }) => unknown;
  setTimeout(cb: () => void, ms: number): unknown;
  ym?: Ym;
  taskusMetrikaStarted?: boolean;
}

/** Start the counter once per page. */
export function startMetrika(env: MetrikaEnv = window as unknown as MetrikaEnv): void {
  if (env.taskusMetrikaStarted) return;
  env.taskusMetrikaStarted = true;
  const queue: Ym =
    env.ym ??
    Object.assign(
      (...args: unknown[]) => {
        (queue.a ??= []).push(args);
      },
      { l: Date.now() },
    );
  env.ym = queue;

  const load = () => {
    const doc = env.document;
    for (const script of Array.from(doc.scripts)) {
      if (script.src === TAG_URL) return;
    }
    const tag = doc.createElement("script");
    tag.async = true;
    tag.src = TAG_URL;
    doc.head.appendChild(tag);
  };
  const idle = () => {
    if (env.requestIdleCallback) env.requestIdleCallback(load, { timeout: 2000 });
    else env.setTimeout(load, 1200);
  };
  if (env.document.readyState === "complete") idle();
  else env.addEventListener("load", idle);

  queue(COUNTER_ID, "init", {
    ...INIT_OPTIONS,
    referrer: env.document.referrer,
    url: env.document.location?.href,
  });
}
