import react from "@vitejs/plugin-react";
import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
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

/** Folders of the packages that end up in the app. Workers are built by themselves, so they add theirs. */
const packages = new Set<string>();
const collected = (): Plugin => ({
  name: "storedit-packages",
  apply: "build",
  transform: {
    filter: { id: /node_modules/ },
    handler(_, id) {
      const m = /^(.*[\\/]node_modules[\\/](?:@[^\\/]+[\\/])?[^\\/?]+)/.exec(id.replace(/^\0/, ""));
      if (m) packages.add(m[1]);
    },
  },
});

/** Writes licences.txt: everyone whose work is in Storedit. web/licences has what is not an npm package. */
function licences(): Plugin {
  return {
    name: "storedit-licences",
    apply: "build",
    generateBundle() {
      const own = (f: string) => readFileSync(new URL(`./licences/${f}.txt`, import.meta.url), "utf8").trim();
      const line = "=".repeat(80), parts = [own("intro"), own("go"), `${line}\nPhosphor icons\n\n${own("phosphor")}`];
      for (const dir of [...packages].sort()) {
        if (!existsSync(`${dir}/package.json`)) continue;
        const p = JSON.parse(readFileSync(`${dir}/package.json`, "utf8")), from = typeof p.repository === "string" ? p.repository : p.repository?.url ?? p.homepage ?? "";
        const texts = readdirSync(dir, { withFileTypes: true }).filter((f) => f.isFile()).map((f) => f.name).filter((f) => /^(licen[cs]e|notice|copying|thirdpartynotices)/i.test(f)).map((f) => readFileSync(`${dir}/${f}`, "utf8").trim());
        const by = typeof p.author === "string" ? p.author : p.author?.name ?? "";
        parts.push([line, `${p.name} ${p.version}, ${p.license ?? "see below"}`, from, "", texts.join("\n\n") || `By ${by || p.name}. The package holds no text of its own.`].join("\n"));
      }
      this.emitFile({ type: "asset", fileName: "licences.txt", source: parts.join("\n\n") + "\n" });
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
        if (!/\.(js|css|html|svg|webmanifest|wasm|mjs|txt)$/.test(f)) continue;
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
  plugins: [react(), collected(), licences(), serviceWorker(), compressed()],
  // public/.gitkeep puts the placeholder back after each build, which Go's embed needs on a fresh clone.
  // Nothing is tucked into the styles as data: the server's security policy refuses fonts that are.
  build: { target: "es2023", emptyOutDir: true, assetsInlineLimit: 0 },
  worker: { format: "es", plugins: () => [collected()] },
  // Has ONNX Runtime take its parts from where cutout.worker.ts says, instead of holding a copy.
  resolve: { conditions: ["onnxruntime-web-use-extern-wasm", ...defaultClientConditions] },
  server: { proxy: { "/api": "http://127.0.0.1:8420" } },
});
