import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  // public/.gitkeep is copied to dist so Go can embed the folder on a fresh checkout.
  build: { outDir: 'dist', emptyOutDir: true },
  server: { host: '127.0.0.1', port: 5199, strictPort: true },
  test: { environment: 'jsdom', setupFiles: 'src/test/setup.ts', css: true },
})
