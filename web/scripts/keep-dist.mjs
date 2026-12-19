// Vite empties dist/ on every build; the Go embed needs dist/ to exist even
// before the first build, so the tracked placeholder is put back.
import { writeFileSync } from "node:fs";

writeFileSync(new URL("../dist/.gitkeep", import.meta.url), "");
