import { describe, expect, it } from "vitest";
import { plural } from "./plural";

describe("plural", () => {
  const forms = ["задача", "задачи", "задач"] as const;
  it.each([
    [0, "задач"],
    [1, "задача"],
    [2, "задачи"],
    [4, "задачи"],
    [5, "задач"],
    [11, "задач"],
    [12, "задач"],
    [14, "задач"],
    [21, "задача"],
    [22, "задачи"],
    [111, "задач"],
    [1538, "задач"],
    [1541, "задача"],
  ])("%i -> %s", (n, want) => {
    expect(plural(n, ...forms)).toBe(want);
  });
});
