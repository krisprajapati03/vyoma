// One vite config builder for every app, so all apps behave the same (alias, proxy, PWA, colors).
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { VitePWA } from 'vite-plugin-pwa'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { readFileSync } from 'node:fs'
import { palette } from '../theme/palette.js'

const sharedDir = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// Serves shared/vite/push-sw.js (phone notifications) at /push-sw.js, in dev and in the build.
const pushWorker = () => {
  const code = () => readFileSync(resolve(sharedDir, 'vite/push-sw.js'), 'utf8')
  return {
    name: 'push-worker',
    configureServer(s) { s.middlewares.use('/push-sw.js', (_, res) => { res.setHeader('Content-Type', 'text/javascript'); res.end(code()) }) },
    generateBundle() { this.emitFile({ type: 'asset', fileName: 'push-sw.js', source: code() }) },
  }
}

/**
 * @param {object} o
 * @param {string} o.root       the app folder (pass import.meta.dirname-like path)
 * @param {number} o.port       dev server port
 * @param {string} o.name       full app name shown when installed
 * @param {string} o.shortName  short name under the icon
 * @param {string} [o.description]
 * @param {boolean} [o.push]    the app shows phone notifications (Web Push)
 */
export function appConfig({ root, port, name, shortName, description = '', push = false }) {
  return defineConfig({
    root,
    // the browser needs the backend origin only to wake a sleeping server; API calls stay on /api
    define: { __API_ORIGIN__: JSON.stringify(process.env.API_URL || '') },
    plugins: [
      vue(),
      push && pushWorker(),
      VitePWA({
        registerType: 'autoUpdate',
        includeAssets: ['icons/apple-touch-icon.png'],
        manifest: {
          name, short_name: shortName, description,
          start_url: '/', scope: '/', display: 'standalone', orientation: 'any',
          theme_color: palette.light.surface, // colors come from the one palette file
          background_color: palette.light.bg,
          icons: [
            { src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png' },
            { src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png' },
            { src: '/icons/maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
          ],
        },
        workbox: {
          // The app shell is cached, but data is ALWAYS live: API calls are never cached.
          ...(push ? { importScripts: ['/push-sw.js'], globIgnores: ['push-sw.js'] } : {}),
          navigateFallback: '/index.html',
          navigateFallbackDenylist: [/^\/api\//],
          globPatterns: ['**/*.{js,css,html,png,svg,woff2}'],
          runtimeCaching: [{ urlPattern: ({ url }) => url.pathname.startsWith('/api/'), handler: 'NetworkOnly' }],
        },
        devOptions: { enabled: false },
      }),
    ],
    resolve: {
      alias: {
        '@': resolve(root, 'src'),
        '@shared': sharedDir,
      },
    },
    server: {
      port,
      strictPort: true,
      host: true, // reachable from a phone on the same Wi-Fi
      fs: { allow: [resolve(sharedDir, '..')] },
      proxy: { '/api': process.env.API_URL || 'http://localhost:8080' },
    },
    preview: { port, strictPort: true, proxy: { '/api': process.env.API_URL || 'http://localhost:8080' } },
  })
}
