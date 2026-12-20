// @vitest-environment node
import { render } from "svelte/server";
import { describe, expect, it } from "vitest";

import Header from "./Header.svelte";
import { aboutHref, aboutItems, productionItems } from "./menu";

// The owner's rule of 20.12.2026: no nested item repeats its top item's link.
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

  it("leaves «Качество» alone in the second row: the board is «Производство» itself", () => {
    // A base of no stand, so the list must take it, not know it.
    expect(productionItems("/elsewhere")).toEqual([
      { href: "/elsewhere/quality", label: "Качество", section: "quality" },
    ]);
  });
});

describe("Header", () => {
  const links = (html: string, from: string, to: string) =>
    [...html.slice(html.indexOf(from), html.indexOf(to, html.indexOf(from)))
      .matchAll(/<a href="([^"]*)"([^>]*)>([^<]*)/g)].map((m) => [m[1], m[3], (m[2] ?? "").includes("aria-current")]);

  for (const section of ["board", "quality"] as const) {
    it(`renders no duplicate of a top item on the ${section} page`, () => {
      const { body } = render(Header, { props: { section } });
      const drop = links(body, 'class="site-bar-sub"', "</ul>");
      expect(drop.map(([href]) => href)).toEqual(aboutItems.map((i) => i.href));
      const row = links(body, 'class="site-subbar"', "</nav>");
      expect(row).toEqual([[expect.stringMatching(/\/quality$/), "Качество", section === "quality"]]);
      // «Производство» of the top row is the way to the board, and it is current.
      expect(body).toMatch(/<a href="[^"]*" aria-current="page">Производство</);
    });
  }
});
