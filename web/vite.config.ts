import react from "@vitejs/plugin-react";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { defineConfig, type Plugin } from "vite";

/**
 * Writes sw.js into the build with the files it keeps: the page, its first
 * script and styles, and the font that is preloaded. Its version changes with
 * them, so a new build replaces what phones kept.
 */
function serviceWorker(): Plugin {
  return {
    name: "storedit-service-worker",
    apply: "build",
    generateBundle(_, bundle) {
      const entry = Object.values(bundle).find((c) => c.type === "chunk" && c.isEntry);
      if (entry?.type !== "chunk") throw new Error("no entry script");
      const fonts = Object.keys(bundle).filter((f) => /hanken-grotesk-latin-wght-normal.*\.woff2$/.test(f));
      const shell = ["/", entry.fileName, ...entry.imports, ...(entry.viteMetadata?.importedCss ?? []), ...fonts].map((f) => (f === "/" ? f : "/" + f));
      const version = createHash("sha256").update(shell.join()).digest("hex").slice(0, 12);
      const source = readFileSync(new URL("./sw.js", import.meta.url), "utf8").replace("__VERSION__", version).replace("__SHELL__", JSON.stringify(shell));
      this.emitFile({ type: "asset", fileName: "sw.js", source });
    },
  };
}

export default defineConfig({
  plugins: [react(), serviceWorker()],
  // public/.gitkeep puts the placeholder back after each build, which Go's embed needs on a fresh clone.
  // Nothing is tucked into the styles as data: the server's security policy refuses fonts that are.
  build: { target: "es2023", emptyOutDir: true, assetsInlineLimit: 0 },
  worker: { format: "es" },
  server: { proxy: { "/api": "http://127.0.0.1:8420" } },
});
