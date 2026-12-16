import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// En Docker el backend se resuelve por el nombre del servicio en auth_net.
const backendTarget = process.env.BACKEND_PROXY_TARGET ?? "http://backend:8080";

// Hosts que Vite acepta en server/preview (el dominio público llega vía proxy inverso).
const allowedHosts = (process.env.ALLOWED_HOSTS ?? "a-415.win,.a-415.win,localhost,127.0.0.1")
  .split(",")
  .map((host) => host.trim())
  .filter(Boolean);

const proxy = {
  "/api/v1": {
    target: backendTarget,
    changeOrigin: false,
    // Añade la IP real del cliente al final de X-Forwarded-For; el backend usa la última.
    xfwd: true,
  },
};

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    host: "0.0.0.0",
    port: 3000,
    strictPort: true,
    allowedHosts,
    proxy,
  },
  preview: {
    host: "0.0.0.0",
    port: 3000,
    strictPort: true,
    allowedHosts,
    proxy,
  },
});
