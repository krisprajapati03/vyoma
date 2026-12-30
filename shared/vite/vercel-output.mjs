// Runs after "vite build". On Vercel only, it writes the Build Output API folder (.vercel/output) so the
// /api proxy can point to the backend given in the API_URL environment variable. A vercel.json rewrite
// cannot read environment variables, which is why the routes are written here.
import { cpSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'

if (!process.env.VERCEL) process.exit(0) // local build: dist/ is all that is needed

const api = (process.env.API_URL || '').trim().replace(/\/+$/, '')
if (!/^https?:\/\//.test(api)) {
  console.error('API_URL is missing or wrong. Set it in Vercel -> Project -> Settings -> Environment Variables, e.g. https://your-api.example.com')
  process.exit(1)
}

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
console.log('Vercel routes written, /api ->', api)
