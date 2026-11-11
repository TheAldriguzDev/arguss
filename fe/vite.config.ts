import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
export default defineConfig({
  plugins: [react()],
  server: { port: 5173, strictPort: true, proxy: { "/api": { target: "http://127.0.0.1:5000", changeOrigin: false } } },
  preview: { port: 4173, strictPort: true, proxy: { "/api": { target: "http://127.0.0.1:5000", changeOrigin: false } } },
  build: {
    rollupOptions: {
      output: {
        manualChunks: {
          charts: ["recharts"],
          vendor: ["react", "react-dom", "react-router-dom"],
        },
      },
    },
  },
});
