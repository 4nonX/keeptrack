import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const server = process.env.KEEPTRACK_DEV_SERVER ?? 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [react()],
  build: { outDir: '../internal/webui/dist', emptyOutDir: true },
  server: {
    proxy: { '/api': server, '/covers': server, '/keeptrack-extension.zip': server, '/keeptrack-extension.xpi': server },
    fs: { allow: ['.', '../extension'] }, // the word lists are shared with the extension
  },
})
