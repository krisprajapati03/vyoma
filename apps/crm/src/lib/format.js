// Small display helpers shared by the CRM pages.
const dateFmt = new Intl.DateTimeFormat('en-IN', { day: '2-digit', month: 'short', year: 'numeric', timeZone: 'Asia/Kolkata' })
const timeFmt = new Intl.DateTimeFormat('en-IN', {
  day: '2-digit', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hour12: true, timeZone: 'Asia/Kolkata',
})

export const fmtDate = (v) => (v ? dateFmt.format(new Date(v.length === 10 ? v + 'T00:00:00+05:30' : v)) : '-')
export const fmtDateTime = (v) => (v ? timeFmt.format(new Date(v)) : '-')

// "in_progress" -> "In progress"
export const label = (s) => {
  const t = String(s || '').replace(/_/g, ' ')
  return t.charAt(0).toUpperCase() + t.slice(1)
}

export const STAGES = ['new', 'contacted', 'demo', 'demo_done', 'trial', 'trial_expired', 'paid', 'not_renewed', 'lost']
// where a lead came from (same list as the server)
export const SOURCES = ['manual', 'website', 'whatsapp', 'instagram', 'facebook', 'google', 'referral', 'walk_in', 'cold_call', 'event', 'other']
export const ACTIVITY_KINDS = [['call', 'Call'], ['follow_up', 'Follow-up'], ['demo', 'Demo'], ['whatsapp', 'WhatsApp'], ['meeting', 'Meeting']]
export const OUTCOMES = [['', 'No outcome'], ['connected', 'Connected'], ['not_picked', 'Not picked'], ['busy', 'Busy'], ['switched_off', 'Switched off'], ['wrong_number', 'Wrong number'], ['callback', 'Call back later'], ['interested', 'Interested'], ['not_interested', 'Not interested'], ['demo_booked', 'Demo booked']]
export const ROLES = [
  { value: 'super_admin', label: 'Super admin' },
  { value: 'sales', label: 'Sales' },
  { value: 'support', label: 'Support' },
  { value: 'finance', label: 'Finance' },
]
export const roleLabel = (r) => ROLES.find((x) => x.value === r)?.label || label(r)

export const daysText = (d) => {
  if (d == null) return ''
  if (d < 0) return `ended ${-d} day${d === -1 ? '' : 's'} ago`
  if (d === 0) return 'ends today'
  return `${d} day${d === 1 ? '' : 's'} left`
}

// the 14 GST state codes people use most; any 2 digit code is accepted by the server
export const STATES = [
  ['01', 'Jammu & Kashmir'], ['02', 'Himachal Pradesh'], ['03', 'Punjab'], ['04', 'Chandigarh'], ['05', 'Uttarakhand'],
  ['06', 'Haryana'], ['07', 'Delhi'], ['08', 'Rajasthan'], ['09', 'Uttar Pradesh'], ['10', 'Bihar'], ['19', 'West Bengal'],
  ['20', 'Jharkhand'], ['21', 'Odisha'], ['22', 'Chhattisgarh'], ['23', 'Madhya Pradesh'], ['24', 'Gujarat'],
  ['27', 'Maharashtra'], ['29', 'Karnataka'], ['30', 'Goa'], ['32', 'Kerala'], ['33', 'Tamil Nadu'], ['36', 'Telangana'],
  ['37', 'Andhra Pradesh'],
]

export async function copyText(text) {
  try { await navigator.clipboard.writeText(text); return true } catch { return false }
}
