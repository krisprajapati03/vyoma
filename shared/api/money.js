// All money is integer paise. Convert only for display and for typing.
const fmt = new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR', minimumFractionDigits: 2 })

export const formatINR = (paise) => fmt.format((paise || 0) / 100)
export const toPaise = (rupees) => Math.round(Number(rupees) * 100)
// 15050 -> "150.5" for an input box
export const toRupees = (paise) => (paise == null ? '' : String(paise / 100))
