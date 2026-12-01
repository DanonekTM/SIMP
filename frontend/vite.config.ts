import { defineConfig } from "vite";
import react from "@vitejs/plugin-react-swc";
import tailwindcss from "@tailwindcss/vite";
import path from "path";
import istanbul from "vite-plugin-istanbul";

// https://vite.dev/config/
export default defineConfig(({ mode }) => ({
  server: {
    host: "::",
    port: 8080,
  },
  plugins: [
    react(),
    tailwindcss(),
    // Only for `npm run test:e2e`: instruments src/ so Playwright can collect window.__coverage__
    process.env.VITE_COVERAGE === "true" &&
      istanbul({
        include: "src/*",
        extension: [".ts", ".tsx"],
        forceBuildInstrument: true,
        requireEnv: false,
      }),
  ].filter(Boolean),
  base: "/admin/",
  // Shown in the footer; the release workflows / Dockerfile set VITE_APP_VERSION
  define: {
    "import.meta.env.VITE_APP_VERSION": JSON.stringify(process.env.VITE_APP_VERSION || "dev"),
  },
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  build: {
    target: "esnext",
    sourcemap: mode === "development" || process.env.VITE_COVERAGE === "true",
  },
  preview: {
    port: 8080,
    strictPort: true,
    host: true,
  },
}));
