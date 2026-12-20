import { afterEach, describe, expect, it, vi } from "vitest";

describe("base", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.resetModules();
  });

  it("drops the trailing slash of the build's base", async () => {
    vi.stubEnv("BASE_URL", "/production/");
    const { base } = await import("./base");
    expect(base).toBe("/production");
  });

  it("is the default of route()", async () => {
    // A path of no stand: route() must take it from the build, not know it.
    vi.stubEnv("BASE_URL", "/elsewhere/");
    const { route } = await import("./quality");
    expect(route("/elsewhere/quality")).toBe("quality");
    expect(route("/production/quality")).toBe("board");
  });
});
