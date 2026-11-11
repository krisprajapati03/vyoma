// Small helpers shared by the Back office (expenses / staff / salary) screens.
export const pad = (n) => String(n).padStart(2, '0')
export const ymd = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
export const ym = (d) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}`
export const todayStr = () => ymd(new Date())
export const thisMonth = () => ym(new Date())

// "2026-05" shifted by n months
export function shiftMonth(m, n) {
  const [y, mo] = m.split('-').map(Number)
  return ym(new Date(y, mo - 1 + n, 1))
}
export function monthLabel(m) {
  const [y, mo] = m.split('-').map(Number)
  return new Date(y, mo - 1, 1).toLocaleDateString('en-IN', { month: 'long', year: 'numeric' })
}
export function dateLabel(s) {
  if (!s) return ''
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y, m - 1, d).toLocaleDateString('en-IN', { day: 'numeric', month: 'short', year: 'numeric' })
}
export function dowLabel(s) {
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y, m - 1, d).toLocaleDateString('en-IN', { weekday: 'short' })
}

export const PAY_MODES = [{ v: 'cash', t: 'Cash' }, { v: 'upi', t: 'UPI' }, { v: 'bank', t: 'Bank' }]
export const EXPENSE_MODES = [...PAY_MODES, { v: 'card', t: 'Card' }]

export const STATUS = {
  present: { short: 'P', text: 'Present' },
  absent: { short: 'A', text: 'Absent' },
  half_day: { short: 'H', text: 'Half day' },
  leave: { short: 'L', text: 'Leave' },
}
export const STATUS_LIST = Object.entries(STATUS).map(([v, o]) => ({ v, ...o }))

// number of days shown as "21.5"
export const days = (n) => (Number.isInteger(n) ? String(n) : n.toFixed(1))
