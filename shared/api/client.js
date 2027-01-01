// Small fetch wrapper used by every app. Each app calls configureApi({ prefix }) once at start,
// so the restaurant app and the CRM never share a session even when served from one domain.
let cfg = { prefix: 'app' }
export function configureApi(c) { cfg = { ...cfg, ...c }; startKeepWarm() }

// ---- Render free plan sleeps after ~15 min idle, and a request that is only PROXIED by Vercel does not wake it
// (the proxy gives up before the ~50s cold start ends). A direct GET to the Render URL does wake it, so:
//  1. warm the server as soon as an app opens and every few minutes while it stays open,
//  2. if a request still fails because the server is asleep, wake it, wait until it is healthy and retry.
// The backend URL comes from the API_URL environment variable at build time (see shared/vite/appConfig.js).
const API_ORIGIN = (typeof __API_ORIGIN__ === 'string' ? __API_ORIGIN__ : '').replace(/\/$/, '')
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const setWaking = (on) => window.dispatchEvent(new CustomEvent('server-waking', { detail: on }))

// no-cors: we do not need to read the answer, only to reach the server. Skipped in local dev (vite proxies /api).
export function warmUp() {
  if (!import.meta.env?.PROD || !API_ORIGIN) return
  fetch(API_ORIGIN + '/livez', { mode: 'no-cors', cache: 'no-store' }).catch(() => {})
}

let keepWarm = false
function startKeepWarm() {
  if (keepWarm || typeof window === 'undefined') return
  keepWarm = true
  warmUp()
  setInterval(() => { if (document.visibilityState === 'visible') warmUp() }, 8 * 60 * 1000)
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') warmUp() })
  window.addEventListener('online', warmUp)
}

let waking = null
function waitForServer(maxMs = 90000) {
  waking ||= (async () => {
    setWaking(true)
    const end = Date.now() + maxMs
    try {
      while (Date.now() < end) {
        warmUp()
        try {
          const r = await fetch('/api/health', { cache: 'no-store', signal: AbortSignal.timeout(15000) })
          if (r.ok) return true
        } catch { /* still starting */ }
        await sleep(3000)
      }
      return false
    } finally { setWaking(false); waking = null }
  })()
  return waking
}

const SK = () => `${cfg.prefix}_session`
const OK = () => `${cfg.prefix}_outlet`
const read = (k) => { try { return localStorage.getItem(k) } catch { return null } }
const write = (k, v) => { try { v == null ? localStorage.removeItem(k) : localStorage.setItem(k, v) } catch { /* ignore */ } }

export function loadSession() { try { return JSON.parse(read(SK())) } catch { return null } }
export function saveSession(s) { write(SK(), s ? JSON.stringify(s) : null) }
export const getOutletId = () => read(OK())
export const saveOutletId = (id) => write(OK(), id)

let refreshing = null

async function refresh() {
  const s = loadSession()
  if (!s?.refresh_token) throw new Error('no session')
  const res = await fetch('/api/auth/refresh', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ refresh_token: s.refresh_token }),
  })
  if (!res.ok) { saveSession(null); throw new Error('session expired') }
  saveSession(await res.json())
}

export async function api(path, { method = 'GET', body, auth = true } = {}, retry = true) {
  const headers = { 'Content-Type': 'application/json' }
  if (auth) {
    const s = loadSession()
    if (s?.access_token) headers.Authorization = `Bearer ${s.access_token}`
    const outlet = getOutletId()
    if (outlet) headers['X-Outlet-ID'] = outlet
  }

  const send = () => fetch('/api' + path, { method, headers, body: body !== undefined ? JSON.stringify(body) : undefined })
  let res
  try {
    res = await send()
  } catch {
    res = null // network error
  }
  // Server asleep / starting: network error, 502 or 503 (a 504 may mean the request already ran, so only GETs retry on it).
  const asleep = !res || res.status === 502 || res.status === 503 || (res.status === 504 && method === 'GET')
  if (asleep) {
    if (navigator.onLine === false) throw new Error('No internet connection. Please check your network.')
    if (await waitForServer()) {
      try { res = await send() } catch { res = null }
    }
    if (!res) throw new Error('Server is not reachable right now. Please try again in a minute.')
  }

  if (res.status === 401 && auth && retry && loadSession()?.refresh_token) {
    try {
      refreshing ||= refresh().finally(() => { refreshing = null })
      await refreshing
      return api(path, { method, body, auth }, false)
    } catch {
      window.dispatchEvent(new Event('session-expired'))
      throw new Error('Session expired. Please sign in again.')
    }
  }
  if (res.status === 204) return null
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    const err = new Error(data.error || `Request failed (${res.status})`)
    err.status = res.status
    throw err
  }
  return data
}
