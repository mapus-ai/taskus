// @vitest-environment node
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";

import { aboutHref, aboutItems, productionItems } from "./menu";

// The owner's rules of 20.12.2026: no drop-down item repeats its top item's
// link; the own menu of a section, its second row, shows all of its pages.
describe("menu", () => {
  it("drops «О проекте» from its own drop-down, the rest in the order of mapus", () => {
    expect(aboutItems.map((i) => [i.href, i.label])).toEqual([
      ["/about/features", "Возможности"],
      ["/terms", "Пользовательское соглашение"],
      ["/terms/paid-services-terms", "Условия платных услуг"],
      ["/privacy", "Персональные данные"],
    ]);
    expect(aboutItems.map((i) => i.href)).not.toContain(aboutHref);
  });

  it("shows both pages of «Производство» in its second row", () => {
    // A base of no stand, so the list must take it, not know it.
    expect(productionItems("/elsewhere")).toEqual([
      { href: "/elsewhere", label: "Доска", section: "board" },
      { href: "/elsewhere/quality", label: "Качество", section: "quality" },
    ]);
  });
});

describe("Header", () => {
  // The build's base, as on a stand (Vitest itself runs with "/").
  // The renderer comes after the reset too: one Svelte runtime for both.
  let Header: typeof import("./Header.svelte").default;
  let render: typeof import("svelte/server").render;
  beforeAll(async () => {
    vi.stubEnv("BASE_URL", "/production/");
    vi.resetModules();
    ({ render } = await import("svelte/server"));
    Header = (await import("./Header.svelte")).default;
  });
  afterAll(() => {
    vi.unstubAllEnvs();
    vi.resetModules();
  });

  const links = (html: string, from: string, to: string) =>
    [...html.slice(html.indexOf(from), html.indexOf(to, html.indexOf(from)))
      .matchAll(/<a href="([^"]*)"([^>]*)>([^<]*)/g)].map((m) => [m[1], m[3], (m[2] ?? "").includes("aria-current")]);

  for (const section of ["board", "quality"] as const) {
    it(`renders the drop-down without its top item and the whole second row on the ${section} page`, () => {
      const { body } = render(Header, { props: { section } });
      const drop = links(body, 'class="site-bar-sub"', "</ul>");
      expect(drop.map(([href]) => href)).toEqual(aboutItems.map((i) => i.href));
      const row = links(body, 'class="site-subbar"', "</nav>");
      expect(row).toEqual([
        ["/production", "Доска", section === "board"],
        ["/production/quality", "Качество", section === "quality"],
      ]);
      // «Производство» of the top row is the way to the board, and it is current.
      expect(body).toContain('<a href="/production" aria-current="page">Производство</a>');
    });
  }
});
