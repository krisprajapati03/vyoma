import { formatINR } from '@shared/api/money'
// Menu prices without ".00", easier to read on a phone: ₹280, but ₹25.50 keeps its paise.
export const rupees = (paise) => formatINR(paise).replace(/\.00$/, '')
