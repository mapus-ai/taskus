import { describe, expect, it } from "vitest";
import type { Card, Snapshot } from "./types";
import {
  latestLine,
  lineText,
  mistypeOf,
  neighbours,
  newCards,
  noticeMaxChars,
  paceMax,
  planLine,
  putWhole,
  replay,
  speedup,
  withoutPending,
  type Step,
} from "./typing";

// A seeded generator, so a failure can be reproduced (the same one as in the
// tests of gate_typing.js in Mapus, warm-up included).
function seeded(seed: number): () => number {
  let state = (seed * 2654435761) >>> 0;
  const next = () => {
    state = (state * 1664525 + 1013904223) >>> 0;
    return state / 0x100000000;
  };
  next();
  next();
  next();
  return next;
}

const card = (id: string, number: number, extra: Partial<Card> = {}): Card => ({
  id,
  number,
  title: `Задача ${number}`,
  priority: "Medium",
  ...extra,
});

const board = (columns: Card[][]): Snapshot => ({
  version: 1,
  loaded_at: "2026-12-20T00:00:00Z",
  counters: { done: 0, day: 0, week: 0, month: 0 },
  columns: columns.map((cards, i) => ({ status: `S${i}`, title: `S${i}`, count: cards.length, cards })),
  labels: [],
});

describe("newCards", () => {
  it("types nothing on the first load", () => {
    expect(newCards(null, board([[card("a", 1)]]))).toEqual([]);
  });
  it("finds the cards the shown board did not have, in board order", () => {
    const shown = board([[card("a", 1)], [card("b", 2)]]);
    const next = board([[card("c", 3), card("a", 1)], [card("b", 2), card("d", 4)]]);
    expect(newCards(shown, next).map((c) => c.number)).toEqual([3, 4]);
  });
  it("does not count a move between columns as new", () => {
    const shown = board([[card("a", 1)], []]);
    const next = board([[], [card("a", 1)]]);
    expect(newCards(shown, next)).toEqual([]);
  });
});

describe("withoutPending", () => {
  const next = board([[card("a", 1), card("c", 3)], [card("b", 2)]]);
  it("keeps a waiting card off its column and out of the count", () => {
    const [first, second] = next.columns.map((c) => withoutPending(c, new Set(["c"])));
    expect(first?.cards.map((c) => c.number)).toEqual([1]);
    expect(first?.count).toBe(1);
    expect(second).toBe(next.columns[1]);
  });
  it("gives back the snapshot's own columns once everything is typed", () => {
    const waiting = new Set(["c"]);
    waiting.delete("c");
    next.columns.forEach((c) => expect(withoutPending(c, waiting)).toBe(c));
  });
});

describe("lineText", () => {
  it("is the number and the title", () => {
    expect(lineText(card("a", 3291, { title: " Строка набора " }))).toBe("#3291 Строка набора");
  });
  it("names another repository", () => {
    expect(lineText(card("a", 250, { repo: "datus", title: "Реки" }))).toBe("datus#250 Реки");
  });
  it("never shows the title of a hidden card", () => {
    expect(lineText(card("a", 7, { hidden: true, title: "секрет" }))).toBe("#7 Задача скрыта");
    expect(lineText(card("a", 8, { title: undefined }))).toBe("#8 Задача скрыта");
  });
});

// Slips, episodes of erasing: one slip noticed late erases several times.
function slips(steps: Step[]): number[] {
  const runs: number[] = [];
  let run = 0;
  for (const step of steps) {
    if ("back" in step) run++;
    else if (run) {
      runs.push(run);
      run = 0;
    }
  }
  if (run) runs.push(run);
  return runs;
}

describe("planLine", () => {
  const text = "#3291 Строка набора: чёрный курсор под «Доска» и счётчиками";

  it("always ends at the text, however it stumbles", () => {
    for (let seed = 1; seed <= 300; seed++) {
      expect(replay(planLine(text, seeded(seed)).steps)).toBe(text);
    }
  });

  it("never slips on the first two characters", () => {
    // random() = 0 makes every later character a slip; the first two stay.
    const steps = planLine("#3291 Строка", () => 0).steps;
    expect(steps.slice(0, 2)).toMatchObject([{ ch: "#" }, { ch: "3" }]);
    expect(steps.some((s) => "back" in s)).toBe(true);
  });

  it("plans nothing for an empty line", () => {
    expect(planLine("", seeded(1)).steps).toEqual([]);
  });

  it("erases back to the slip and retypes from there", () => {
    let seen = 0;
    for (let seed = 1; seed <= 300; seed++) {
      const { steps } = planLine(text, seeded(seed));
      if (!steps.some((s) => "back" in s)) continue;
      seen++;
      // After every run of erasing the shown text is a clean prefix again.
      const chars: string[] = [];
      for (let i = 0; i < steps.length; i++) {
        const step = steps[i]!;
        if ("back" in step) chars.pop();
        else chars.push(step.ch);
        const next = steps[i + 1];
        if ("back" in step && !(next && "back" in next)) expect(text.startsWith(chars.join(""))).toBe(true);
      }
    }
    expect(seen).toBeGreaterThan(0);
  });

  it("notices a slip within ten characters", () => {
    for (let seed = 1; seed <= 200; seed++) {
      for (const run of slips(planLine(text.repeat(3), seeded(seed)).steps)) {
        expect(run).toBeLessThanOrEqual(noticeMaxChars + 1);
      }
    }
  });

  it("slips rarely", () => {
    let count = 0;
    let chars = 0;
    for (let seed = 1; seed <= 60; seed++) {
      count += slips(planLine(text.repeat(4), seeded(seed)).steps).length;
      chars += [...text.repeat(4)].length;
    }
    expect(count).toBeGreaterThan(0);
    expect(count / chars).toBeLessThan(0.015);
  });

  it("varies the pace, and a faster hand misses more", () => {
    const paces = new Set<number>();
    for (let seed = 1; seed <= 20; seed++) paces.add(Math.round(planLine("#1 Задача", seeded(seed)).pace));
    expect(paces.size).toBeGreaterThan(5);
    const fast = planLine("#1 Задача", () => 0.02);
    const slow = planLine("#1 Задача", () => 0.98);
    expect(fast.pace).toBeLessThan(slow.pace);
    expect(fast.typoChance).toBeGreaterThan(slow.typoChance);
  });

  it("keeps delays positive and bounded", () => {
    for (let seed = 1; seed <= 50; seed++) {
      for (const step of planLine(text, seeded(seed)).steps) {
        expect(step.delay).toBeGreaterThan(0);
        expect(step.delay).toBeLessThan(paceMax * 8);
      }
    }
  });

  it("never splits a character outside the basic plane", () => {
    const emoji = "#5 Ракета 🚀 и 𝔸 полетели";
    for (let seed = 1; seed <= 100; seed++) expect(replay(planLine(emoji, seeded(seed)).steps)).toBe(emoji);
  });
});

describe("mistypeOf", () => {
  it("hits a keyboard neighbour and keeps the case", () => {
    expect(neighbours("ы")).toContain("в");
    expect(neighbours("ы")).not.toContain("ю");
    expect(neighbours("s")).toContain("d");
    expect(mistypeOf("7", seeded(3))).toBeNull();
    const wrong = mistypeOf("Ф", seeded(11));
    expect(wrong).not.toBeNull();
    expect(wrong).toBe(wrong?.toUpperCase());
  });
});

describe("putWhole", () => {
  it("types up to ten waiting lines and puts the older rest down whole", () => {
    expect(putWhole(0)).toBe(0);
    expect(putWhole(10)).toBe(0);
    expect(putWhole(11)).toBe(1);
    expect(putWhole(100)).toBe(90);
  });
});

describe("speedup", () => {
  it("grows with the queue and stops at four", () => {
    expect(speedup(0)).toBe(1);
    expect(speedup(1)).toBe(1);
    expect(speedup(3)).toBe(2);
    expect(speedup(7)).toBe(4);
    expect(speedup(100)).toBe(4);
  });
});

describe("latestLine", () => {
  const snap = (latest?: string): Snapshot => ({
    version: 1,
    loaded_at: "2026-12-20T00:00:00Z",
    counters: { done: 0, day: 0, week: 0, month: 0 },
    labels: [],
    latest,
    columns: [
      { status: "Todo", title: "Бэклог", count: 1, cards: [{ id: "a", number: 1, title: "Один", priority: "Medium" }] },
      {
        status: "Ready",
        title: "Проработаны",
        count: 2,
        cards: [
          { id: "b", number: 2, title: "Два", priority: "Medium" },
          { id: "c", number: 3, hidden: true, priority: "High" },
        ],
      },
    ],
  });
  it("is the line of the card added last, in any column", () => {
    expect(latestLine(snap("b"))).toBe("#2 Два");
    expect(latestLine(snap("c"))).toBe("#3 Задача скрыта");
  });
  it("is none without a latest card or when it left the board", () => {
    expect(latestLine(snap())).toBeNull();
    expect(latestLine(snap("gone"))).toBeNull();
  });
});
