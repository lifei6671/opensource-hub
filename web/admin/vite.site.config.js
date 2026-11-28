import { defineConfig } from 'vite'
import tailwindcss from '@tailwindcss/vite'
import { fileURLToPath, URL } from 'node:url'
export default defineConfig({
  base: '/site/',
  plugins: [tailwindcss()],
  build: {
    outDir: '../site/dist', emptyOutDir: true, manifest: true,
    rollupOptions: { input: fileURLToPath(new URL('./public-site/main.js',import.meta.url)) },
  },
})
