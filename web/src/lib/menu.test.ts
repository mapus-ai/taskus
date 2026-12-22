// @vitest-environment node
import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";

import { currentSection, dropdown, secondRow, sections, type Section } from "./menu";

// The owner's rules of 20.12.2026, for any section, present or future:
// - the active section has no drop-down: its second row is its menu;
// - a drop-down never repeats its top item's link;
// - the second row shows all the pages of the active section.
describe("menu", () => {
  const all = sections("/elsewhere");
  const by = (key: string) => all.find((s) => s.key === key)!;
  const hrefs = (pages: readonly { href: string }[]) => pages.map((p) => p.href);

  it("lists the sections of mapus in its order", () => {
    expect(all.map((s) => [s.key, s.href, s.label])).toEqual([
      ["home", "/", "Главная"],
      ["production", "/elsewhere", "Производство"],
      ["about", "/about", "О проекте"],
    ]);
    expect(currentSection).toBe("production");
  });

  it("gives the active section no drop-down and the others theirs without a duplicate", () => {
    expect(dropdown(by("production"), "production")).toEqual([]);
    expect(dropdown(by("home"), "production")).toEqual([]);
    expect(hrefs(dropdown(by("about"), "production"))).toEqual([
      "/about/features",
      "/terms",
      "/terms/paid-services-terms",
      "/privacy",
    ]);
    // The same sections seen from «О проекте» (the pages of mapus there).
    expect(dropdown(by("about"), "about")).toEqual([]);
    expect(hrefs(dropdown(by("production"), "about"))).toEqual(["/elsewhere/quality", "/elsewhere/face"]);
  });

  it("holds for a section added later", () => {
    const blog: Section = {
      key: "blog",
      href: "/blog",
      label: "Блог",
      pages: [
        { key: "blog", href: "/blog", label: "Блог" },
        { key: "news", href: "/blog/news", label: "Новости" },
      ],
    };
    expect(hrefs(dropdown(blog, "production"))).toEqual(["/blog/news"]);
    expect(dropdown(blog, "blog")).toEqual([]);
    expect(hrefs(secondRow([...all, blog], "blog"))).toEqual(["/blog", "/blog/news"]);
  });

  it("shows all the pages of the active section in its second row", () => {
    expect(secondRow(all, "production").map((p) => [p.key, p.href, p.label])).toEqual([
      ["board", "/elsewhere", "Задачи"],
      ["quality", "/elsewhere/quality", "Качество"],
      ["face", "/elsewhere/face", "Лицо"],
    ]);
    expect(secondRow(all, "about")[0]!.href).toBe("/about");
  });
});

describe("Header", () => {
  // The build's base, as on a stand (Vitest itself runs with "/"). The
  // renderer comes after the reset too: one Svelte runtime for both.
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

  for (const section of ["board", "quality", "face"] as const) {
    it(`renders the active «Производство» as a plain current link on the ${section} page`, () => {
      const { body } = render(Header, { props: { section } });
      // One drop-down, one caret: «О проекте»'s; none at «Производство».
      expect(body.match(/class="site-bar-sub"/g)).toHaveLength(1);
      expect(body.match(/site-bar-caret/g)).toHaveLength(1);
      expect(body).toContain('<a href="/production" aria-current="page">Производство</a>');
      expect(body).not.toContain('aria-label="Производство"><li>');
      expect(links(body, 'class="site-bar-sub"', "</ul>").map(([href]) => href)).toEqual([
        "/about/features",
        "/terms",
        "/terms/paid-services-terms",
        "/privacy",
      ]);
      expect(links(body, 'class="site-subbar"', "</nav>")).toEqual([
        ["/production", "Задачи", section === "board"],
        ["/production/quality", "Качество", section === "quality"],
        ["/production/face", "Лицо", section === "face"],
      ]);
    });
  }
});
