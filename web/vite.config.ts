import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [react()],
  // public/.gitkeep puts the placeholder back after each build, which Go's embed needs on a fresh clone.
  // Nothing is tucked into the styles as data: the server's security policy refuses fonts that are.
  build: { target: "es2023", emptyOutDir: true, assetsInlineLimit: 0 },
  server: { proxy: { "/api": "http://127.0.0.1:8420" } },
});
