import { describe, expect, it } from "vitest";
import { cardMatches, filterColumn, queryWords, readQuery, withQuery } from "./search";
import type { Card, Column } from "./types";

const card = (over: Partial<Card>): Card => ({ id: `c${over.number ?? 1}`, number: 1, priority: "Medium", ...over });

const step = card({
  number: 3246,
  title: "Кадастровые слои: участки и здания",
  assignee: "Марина",
  parent: { number: 3237 },
});
const datus = card({ number: 250, repo: "datus", title: "Ёлки в OSM", parent: { number: 1363 } });
const hidden = card({ number: 3300, hidden: true, title: "секретное", assignee: "Леонид" });

describe("queryWords", () => {
  it("splits by spaces, lower case, ё as е", () => {
    expect(queryWords("  Ёлки   OSM ")).toEqual(["елки", "osm"]);
    expect(queryWords("   ")).toEqual([]);
  });
});

describe("cardMatches", () => {
  it("finds by the number, with or without #", () => {
    expect(cardMatches(step, queryWords("3246"))).toBe(true);
    expect(cardMatches(step, queryWords("#3246"))).toBe(true);
    expect(cardMatches(step, queryWords("324"))).toBe(false);
  });

  it("finds by the parent", () => {
    expect(cardMatches(step, queryWords("3237"))).toBe(true);
    expect(cardMatches(datus, queryWords("#1363"))).toBe(true);
  });

  it("a named repository must match", () => {
    expect(cardMatches(datus, queryWords("datus#250"))).toBe(true);
    expect(cardMatches(datus, queryWords("mapus#250"))).toBe(false);
    expect(cardMatches(datus, queryWords("250"))).toBe(true);
    expect(cardMatches(datus, queryWords("datus"))).toBe(true);
    expect(cardMatches(step, queryWords("datus"))).toBe(false);
  });

  it("finds by words of the title and the assignee, every word", () => {
    expect(cardMatches(step, queryWords("кадастр"))).toBe(true);
    expect(cardMatches(step, queryWords("марин"))).toBe(true);
    expect(cardMatches(step, queryWords("здания марина"))).toBe(true);
    expect(cardMatches(step, queryWords("здания роман"))).toBe(false);
    expect(cardMatches(datus, queryWords("елки"))).toBe(true);
  });

  it("a bare number in the title counts, a named one does not", () => {
    const mention = card({ number: 10, title: "После #3237 — повтор" });
    expect(cardMatches(mention, queryWords("3237"))).toBe(true);
    expect(cardMatches(mention, queryWords("datus#3237"))).toBe(false);
  });

  it("a hidden card is not searched by its title", () => {
    expect(cardMatches(hidden, queryWords("секретное"))).toBe(false);
    expect(cardMatches(hidden, queryWords("3300 леонид"))).toBe(true);
  });

  it("an empty query keeps every card", () => {
    expect(cardMatches(hidden, [])).toBe(true);
  });
});

describe("filterColumn", () => {
  const column: Column = { status: "Todo", title: "Очередь", count: 3, cards: [step, datus, hidden] };

  it("keeps the cards found and counts them", () => {
    const out = filterColumn(column, queryWords("3237"));
    expect(out.cards.map((c) => c.number)).toEqual([3246]);
    expect(out.count).toBe(1);
  });

  it("an empty query returns the column itself", () => {
    expect(filterColumn(column, [])).toBe(column);
  });
});

describe("the query in the address", () => {
  const page = "https://mapus.ai/production";

  it("reads ?q=", () => {
    expect(readQuery("?q=3246")).toBe("3246");
    expect(readQuery("?q=%233237+%D0%BC%D0%B0%D1%80%D0%B8%D0%BD%D0%B0")).toBe("#3237 марина");
    expect(readQuery("")).toBe("");
  });

  it("writes the query, trimmed, and reads it back", () => {
    const at = withQuery(page, "  #3237 марина ");
    expect(at.startsWith("/production?q=")).toBe(true);
    expect(readQuery(at.slice(at.indexOf("?")))).toBe("#3237 марина");
  });

  it("drops an empty query and keeps other parameters and the hash", () => {
    expect(withQuery(`${page}?q=3246`, "  ")).toBe("/production");
    expect(withQuery(`${page}?utm=x&q=1#top`, "")).toBe("/production?utm=x#top");
    expect(withQuery(`${page}?utm=x#top`, "datus")).toBe("/production?utm=x&q=datus#top");
  });
});
