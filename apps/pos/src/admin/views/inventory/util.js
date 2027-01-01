// Small helpers for the inventory screens.
export const UNITS = ['kg', 'g', 'l', 'ml', 'pcs']

// units that can be shown instead of the base unit
export const displayChoices = (unit) => ({ kg: ['g'], g: ['kg'], l: ['ml'], ml: ['l'], pcs: [] }[unit] || [])

const FACTOR = { 'kg>g': 1000, 'g>kg': 0.001, 'l>ml': 1000, 'ml>l': 0.001 }

// 2.5 kg shown in g -> "2,500 g"
export function qtyText(qty, unit, displayUnit) {
  const n = Number(qty) || 0
  const f = displayUnit && FACTOR[`${unit}>${displayUnit}`]
  const v = f ? n * f : n
  const u = f ? displayUnit : unit
  return `${(Math.round(v * 1000) / 1000).toLocaleString('en-IN', { maximumFractionDigits: 3 })} ${u}`
}

export const num = (n) => (Math.round((Number(n) || 0) * 1000) / 1000).toLocaleString('en-IN', { maximumFractionDigits: 3 })

export const dateTime = (s) => {
  const d = new Date(s)
  return isNaN(d) ? s : d.toLocaleString('en-IN', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' })
}

export const today = () => new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Kolkata' })
