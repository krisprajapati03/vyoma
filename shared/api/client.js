// Small fetch wrapper used by every app. Each app calls configureApi({ prefix }) once at start,
// so the Admin, POS and CRM apps never share a session even when served from one domain.
let cfg = { prefix: 'app' }
export function configureApi(c) { cfg = { ...cfg, ...c } }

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

  let res
  try {
    res = await fetch('/api' + path, { method, headers, body: body !== undefined ? JSON.stringify(body) : undefined })
  } catch {
    throw new Error('No internet connection. Please check your network.')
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
