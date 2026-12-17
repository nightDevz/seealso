import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import { cpSync, createReadStream, existsSync, statSync } from 'node:fs'
import { join, normalize, resolve } from 'node:path'
import type { Plugin } from 'vite'

// Excalidraw draws text with its own fonts. They are served from
// /vendor/excalidraw/ so that showing a drawing sends nothing to anyone else.
// Excalidraw also lists a public CDN (esm.sh) as a fallback for every font,
// and the browser does go there; the build replaces that fallback with this
// server, and fails if a new Excalidraw version no longer has it where it is
// expected, rather than quietly calling the CDN again.
function excalidrawFonts(): Plugin {
  const from = resolve(import.meta.dirname, 'node_modules/@excalidraw/excalidraw/dist/prod/fonts')
  const prefix = '/vendor/excalidraw/fonts/'
  let outDir = 'dist'
  return {
    name: 'seealso-excalidraw-fonts',
    configResolved(config) {
      outDir = resolve(config.root, config.build.outDir)
    },
    configureServer(server) {
      server.middlewares.use((req, res, next) => {
        const url = (req.url ?? '').split('?')[0]
        if (!url.startsWith(prefix)) return next()
        const file = normalize(join(from, decodeURIComponent(url.slice(prefix.length))))
        if (!file.startsWith(from) || !existsSync(file) || !statSync(file).isFile()) return next()
        res.setHeader('Content-Type', 'font/woff2')
        createReadStream(file).pipe(res)
      })
    },
    transform(code, id) {
      if (!id.includes('@excalidraw/excalidraw') || !code.includes('esm.sh/')) return
      const fallback = /"ASSETS_FALLBACK_URL",`https:\/\/esm\.sh\/\$\{[^`]*`[^`]*`:"@excalidraw\/excalidraw"\}\/dist\/prod\/`/
      if (!fallback.test(code)) this.error(`Excalidraw's font fallback (esm.sh) changed shape in ${id}; update the replacement in vite.config.ts`)
      return { code: code.replace(fallback, '"ASSETS_FALLBACK_URL",globalThis.location.origin+"/vendor/excalidraw/"'), map: null }
    },
    closeBundle() {
      cpSync(from, join(outDir, prefix), { recursive: true })
    },
  }
}

// In development the Go server runs on 7480 and Vite proxies to it, so the
// browser sees one origin, as it does in production.
const server = process.env.SEEALSO_SERVER ?? 'http://127.0.0.1:7480'

export default defineConfig({
  plugins: [react(), excalidrawFonts()],
  server: {
    port: 5173,
    proxy: {
      '/api': { target: server, ws: true },
      '/git': server,
      '/mcp': server,
      '/sandbox': server,
    },
  },
  build: { outDir: 'dist', chunkSizeWarningLimit: 3000 },
  optimizeDeps: { exclude: ['@d2lang/d2'] },
  test: { environment: 'node', include: ['src/**/*.test.ts'] },
})
