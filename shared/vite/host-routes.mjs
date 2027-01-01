// Runs after "vite build". On Vercel or Netlify it writes the /api proxy to the backend given in the
// API_URL environment variable (their static config files cannot read environment variables).
import { cpSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'

const { VERCEL, NETLIFY } = process.env
if (!VERCEL && !NETLIFY) process.exit(0) // local build or another host: dist/ is all that is needed

const api = (process.env.API_URL || '').trim().replace(/\/+$/, '')
if (!/^https?:\/\//.test(api)) {
  console.error('API_URL is missing or wrong. Add it in your host\'s environment variables, e.g. https://your-api.example.com')
  process.exit(1)
}

if (NETLIFY) {
  // first matching rule wins; 200 = proxy (the address in the browser does not change)
  writeFileSync('dist/_redirects', `/api/*  ${api}/api/:splat  200!\n/*  /index.html  200\n`)
} else {
  // Vercel Build Output API
  rmSync('.vercel/output', { recursive: true, force: true })
  mkdirSync('.vercel/output', { recursive: true })
  cpSync('dist', '.vercel/output/static', { recursive: true })
  writeFileSync('.vercel/output/config.json', JSON.stringify({
    version: 3,
    routes: [
      { src: '^/api/(.*)$', dest: `${api}/api/$1` },
      { handle: 'filesystem' }, // real files (js, css, icons, sw.js)
      { src: '^/.*$', dest: '/index.html' }, // every other address is a page of the app
    ],
  }, null, 2))
}
console.log('API routes written, /api ->', api)
