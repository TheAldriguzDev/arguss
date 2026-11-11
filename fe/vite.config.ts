import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Keep /api on the frontend origin so Flask's cookies and origin check work.
// A production host must provide the same reverse-proxy route.
const proxy = {
  "/api": { target: "http://127.0.0.1:5000", changeOrigin: false },
};

export default defineConfig({
  plugins: [react()],
  server: { port: 5173, strictPort: true, proxy },
  preview: { port: 4173, strictPort: true, proxy },
});
