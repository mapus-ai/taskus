import { svelte } from "@sveltejs/vite-plugin-svelte";
import { defineConfig } from "vitest/config";

// The page lives under /workshop behind nginx; the Go server serves dist/
// from the binary. `npm run dev` proxies the JSON to a local taskus and
// /static (the shared style sheet of mapus) to mapus.ai.
export default defineConfig({
  base: "/workshop/",
  plugins: [svelte()],
  build: {
    outDir: "dist",
    emptyOutDir: true,
    assetsDir: "assets",
    // The polyfill would be an inline script, which the CSP forbids.
    modulePreload: { polyfill: false },
    // Fonts stay files: a data: URL is not allowed by the CSP either.
    assetsInlineLimit: 0,
    sourcemap: false,
  },
  server: {
    proxy: {
      "/workshop/api": "http://127.0.0.1:8080",
      "/workshop/healthz": "http://127.0.0.1:8080",
      // The shared style sheet and its fonts live in mapus.
      "/static": { target: "https://mapus.ai", changeOrigin: true },
    },
  },
  test: {
    include: ["src/**/*.test.ts"],
  },
});
