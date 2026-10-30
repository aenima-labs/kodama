import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { viteSingleFile } from "vite-plugin-singlefile";

// SINGLE=1 builds one self-contained HTML (fonts inlined) that opens from disk.
const single = process.env.SINGLE === "1";

export default defineConfig({
  plugins: [react(), ...(single ? [viteSingleFile()] : [])],
  base: "./",
  build: {
    outDir: process.env.OUT_DIR ?? "dist",
    emptyOutDir: true,
    assetsInlineLimit: single ? 100_000_000 : 4096,
    chunkSizeWarningLimit: 4000,
  },
  server: { host: "127.0.0.1", strictPort: false },
});
