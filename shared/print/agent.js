// Browser side of the print agent (backend/cmd/printagent). Nothing here throws: every call answers { ok, error }.
import { billToEscPos, kotToEscPos, cancelSlipToEscPos } from './receipts.js'

const KEY = 'pos.print'
const DEFAULTS = {
  enabled: false,
  agentUrl: 'http://127.0.0.1:9101',
  billPrinter: '', // Windows printer name or tcp://192.168.1.50:9100
  kotPrinter: '',
  width: 48, // 48 = 80mm paper, 32 = 58mm
  autoPrintKot: false,
  autoPrintBill: false,
  copies: 1,
  raster: true, // print text as a bold image: darker than the printer's own thin font
}

export function getPrintSettings() {
  try {
    const raw = JSON.parse(localStorage.getItem(KEY) || '{}')
    const s = { ...DEFAULTS, ...raw }
    s.width = s.width === 32 ? 32 : 48
    s.copies = Math.min(5, Math.max(1, Number(s.copies) || 1))
    return s
  } catch {
    return { ...DEFAULTS }
  }
}

export function savePrintSettings(patch) {
  const s = { ...getPrintSettings(), ...patch }
  try { localStorage.setItem(KEY, JSON.stringify(s)) } catch { /* private mode: settings last until reload */ }
  return s
}

const base = () => (getPrintSettings().agentUrl || DEFAULTS.agentUrl).replace(/\/+$/, '')

async function call(path, init, timeoutMs = 8000) {
  const ctl = new AbortController()
  const t = setTimeout(() => ctl.abort(), timeoutMs)
  try {
    const res = await fetch(base() + path, { ...init, signal: ctl.signal })
    const body = await res.json().catch(() => ({}))
    if (!res.ok) return { ok: false, error: body.error || `Print agent answered ${res.status}` }
    return { ok: true, ...body }
  } catch {
    return { ok: false, error: 'Print agent is not running on this computer. Start printagent.exe and try again.' }
  } finally { clearTimeout(t) }
}

export const agentStatus = () => call('/status', undefined, 2500)

export async function listPrinters() {
  const r = await call('/printers')
  return r.ok ? { ok: true, printers: r.printers || [] } : { ok: false, printers: [], error: r.error }
}

export function printRaw(printer, base64, copies = 1) {
  if (!printer) return Promise.resolve({ ok: false, error: 'Choose a printer in Print settings first.' })
  return call('/print', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ printer, data: base64, copies }),
  }, 20000)
}

function run(printerKey, build) {
  const s = getPrintSettings()
  if (!s.enabled) return Promise.resolve({ ok: false, error: 'Thermal printing is switched off in Print settings.', skipped: true })
  try {
    return printRaw(s[printerKey], build(s).toBase64(), printerKey === 'billPrinter' ? s.copies : 1)
  } catch (e) {
    return Promise.resolve({ ok: false, error: 'Could not prepare the print: ' + (e?.message || e) })
  }
}

export const printBill = (detail) => run('billPrinter', (s) => billToEscPos(detail, { width: s.width, raster: s.raster !== false }))
export const printKot = (kot, opts = {}) => run('kotPrinter', (s) => kotToEscPos(kot, { width: s.width, raster: s.raster !== false, ...opts }))
export const printCancel = (slip) => run('kotPrinter', (s) => cancelSlipToEscPos(slip, { width: s.width, raster: s.raster !== false }))
