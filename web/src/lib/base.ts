// The base path of the pages ("/production"), from `base` of vite.config.ts:
// the build bakes it in, so the server's base_path must say the same.
export const base = import.meta.env.BASE_URL.replace(/\/$/, "");
