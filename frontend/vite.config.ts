import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import tailwindcss from "@tailwindcss/vite";
import wails from "@wailsio/runtime/plugins/vite";

const root = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: Number(process.env.WAILS_VITE_PORT) || 9245,
    strictPort: true,
  },
  plugins: [vue(), tailwindcss(), wails("./bindings")],
  resolve: {
    alias: [
      ...(process.env.VITE_SHOTS === "1"
        ? [{ find: "@/lib/wails", replacement: path.resolve(root, "src/shots/wails.ts") }]
        : []),
      { find: "@", replacement: path.resolve(root, "./src") },
    ],
  },
});
