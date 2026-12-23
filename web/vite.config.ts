import react from "@vitejs/plugin-react";
import { createHash } from "node:crypto";
import { readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { gzipSync } from "node:zlib";
import { defaultClientConditions, defineConfig, type Plugin } from "vite";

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

/**
 * Puts a compressed copy beside every script, style and page, for the server to send instead.
 * WebAssembly is only kept that way: it is large, and browsers that run it can read that.
 */
function compressed(): Plugin {
  let dir = "";
  return {
    name: "storedit-compressed",
    apply: "build",
    configResolved: (c) => { dir = c.build.outDir; },
    closeBundle() {
      for (const f of readdirSync(dir, { recursive: true, encoding: "utf8" })) {
        if (!/\.(js|css|html|svg|webmanifest|wasm|mjs)$/.test(f)) continue;
        const whole = readFileSync(`${dir}/${f}`), small = gzipSync(whole, { level: 9 });
        if (small.length < 0.95 * whole.length) {
          writeFileSync(`${dir}/${f}.gz`, small);
          if (f.endsWith(".wasm")) rmSync(`${dir}/${f}`);
        }
      }
    },
  };
}

export default defineConfig({
  plugins: [react(), serviceWorker(), compressed()],
  // public/.gitkeep puts the placeholder back after each build, which Go's embed needs on a fresh clone.
  // Nothing is tucked into the styles as data: the server's security policy refuses fonts that are.
  build: { target: "es2023", emptyOutDir: true, assetsInlineLimit: 0 },
  worker: { format: "es" },
  // Has ONNX Runtime take its parts from where cutout.worker.ts says, instead of holding a copy.
  resolve: { conditions: ["onnxruntime-web-use-extern-wasm", ...defaultClientConditions] },
  server: { proxy: { "/api": "http://127.0.0.1:8420" } },
});
