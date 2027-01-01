// Small helpers shared by the report tabs. Dates are plain 'YYYY-MM-DD' strings in India time (IST).
import { formatINR } from '@shared/api/money'
import { loadSession, getOutletId, api } from '@shared/api/client'

const pad = (n) => String(n).padStart(2, '0')
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

// today in IST, whatever the phone's own time zone is
export function todayIST() {
  return new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Kolkata' })
}
const toDate = (s) => { const [y, m, d] = s.split('-').map(Number); return new Date(Date.UTC(y, m - 1, d)) }
const toStr = (dt) => `${dt.getUTCFullYear()}-${pad(dt.getUTCMonth() + 1)}-${pad(dt.getUTCDate())}`
export function addDays(s, n) { const d = toDate(s); d.setUTCDate(d.getUTCDate() + n); return toStr(d) }
export const isDate = (s) => /^\d{4}-\d{2}-\d{2}$/.test(s || '') && toStr(toDate(s)) === s
export const daysBetween = (a, b) => Math.round((toDate(b) - toDate(a)) / 86400000) + 1

export function presetRange(key) {
  const t = todayIST()
  const d = toDate(t)
  switch (key) {
    case 'today': return { from: t, to: t }
    case 'yesterday': { const y = addDays(t, -1); return { from: y, to: y } }
    case '7d': return { from: addDays(t, -6), to: t }
    case 'month': return { from: toStr(new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), 1))), to: t }
    case 'lastmonth': return {
      from: toStr(new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() - 1, 1))),
      to: toStr(new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), 0))),
    }
    default: return { from: t, to: t }
  }
}
export function matchPreset(from, to) {
  return ['today', 'yesterday', '7d', 'month', 'lastmonth'].find((k) => { const r = presetRange(k); return r.from === from && r.to === to }) || 'custom'
}

export function fmtDay(s) { const [, m, d] = s.split('-').map(Number); return `${d} ${MONTHS[m - 1]}` }
export function fmtDayLong(s) { const [y, m, d] = s.split('-').map(Number); return `${d} ${MONTHS[m - 1]} ${y}` }
export function fmtRange(from, to) { return from === to ? fmtDayLong(from) : `${fmtDayLong(from)} to ${fmtDayLong(to)}` }
export function fmtDateTime(iso) {
  if (!iso) return ''
  return new Date(iso).toLocaleString('en-IN', { timeZone: 'Asia/Kolkata', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hour12: true })
}
export const money = (p) => formatINR(p)
export const num = (n) => new Intl.NumberFormat('en-IN').format(n || 0)
export const pct = (v) => (v == null ? '' : `${v}%`)
export function hourLabel(h) { const h12 = h % 12 === 0 ? 12 : h % 12; return `${h12}${h < 12 ? 'am' : 'pm'}` }
export const rateLabel = (bp) => `${bp / 100}%`
export const methodLabel = (m) => ({ cash: 'Cash', upi: 'UPI', card: 'Card', other: 'Other' }[m] || m)

async function rawGet(url) {
  const headers = {}
  const s = loadSession()
  if (s?.access_token) headers.Authorization = `Bearer ${s.access_token}`
  const o = getOutletId()
  if (o) headers['X-Outlet-ID'] = o
  return fetch(url, { headers })
}

// Fetch url (with auth headers) and save the response as a file. Goes through fetch + blob
// because the API needs the Authorization header (a plain <a href> can't send one).
async function downloadFrom(url, fallbackName) {
  let res
  try { res = await rawGet(url) } catch { throw new Error('No internet connection. Please check your network.') }
  if (res.status === 401) { // token expired: api() refreshes it, then try once more
    try { await api('/me'); res = await rawGet(url) } catch { throw new Error('Session expired. Please sign in again.') }
  }
  if (!res.ok) {
    const j = await res.json().catch(() => ({}))
    throw new Error(j.error || `Download failed (${res.status})`)
  }
  const cd = res.headers.get('Content-Disposition') || ''
  const name = (/filename="?([^";]+)"?/.exec(cd) || [])[1] || fallbackName
  const blob = await res.blob()
  const href = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = href
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(href), 2000)
}

// Download one report as CSV.
export async function downloadCsv(path, params) {
  const url = '/api' + path + '?' + new URLSearchParams({ ...params, format: 'csv' }).toString()
  await downloadFrom(url, 'report.csv')
}

// Download every report tab for this range, bundled as one zip.
export async function downloadExportZip(from, to) {
  const url = '/api/reports/export?' + new URLSearchParams({ from, to }).toString()
  await downloadFrom(url, 'sales-export.zip')
}
