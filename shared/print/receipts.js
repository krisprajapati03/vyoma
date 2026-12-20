// Turns server data into ESC/POS bytes. These mirror what the on-screen 80mm previews show
// (shared/ui/BillPreview80mm.vue and CancelSlip80mm.vue), so the printed paper looks like the preview.
import { EscPos } from './escpos.js'
import { RasterPos, canRaster } from './raster.js'
import { formatINR } from '../api/money.js'
import { formatWeight } from '../api/weight.js'

const money = (p) => formatINR(p).replace('₹', '') // like the preview: no symbol inside the table
const rs = (p, raster) => (raster ? '₹' : 'Rs.') + money(p)
const make = (width, raster) => (raster && canRaster() ? new RasterPos(width) : new EscPos(width))
const TYPE = { dine_in: 'Dine In', takeaway: 'Takeaway', delivery: 'Delivery' }
const METHOD = { cash: 'Cash', upi: 'UPI', card: 'Card', other: 'Other' }
const when = (iso) => new Date(iso).toLocaleString('en-IN', { dateStyle: 'short', timeStyle: 'short' })
const qtyText = (l) => (l.weight_g ? formatWeight(l.weight_g) : String(l.qty))

// variant ("Half") and add-ons ("+ Extra cheese") under the item name
function printExtras(p, l, withPrice) {
  if (l.variant_name) p.println('  ' + l.variant_name)
  for (const m of l.modifiers || []) {
    p.line('  + ' + m.name, withPrice && m.price ? money(m.price * (l.qty || 1)) : '')
  }
}

function upiLink(o, amount, note) {
  return `upi://pay?pa=${encodeURIComponent(o.upi_id)}&pn=${encodeURIComponent(o.name || '')}` +
    `&am=${(amount / 100).toFixed(2)}&tn=${encodeURIComponent(note || 'Bill')}&cu=INR`
}

// detail = BillDetail from the server (bill, outlet, lines, table_name, order_type)
export function billToEscPos(detail, { width = 48, openDrawer = false, raster = false } = {}) {
  const b = detail.bill
  const o = detail.outlet || {}
  const isTax = b.document_type === 'tax_invoice'
  const half = (b.gst_rate_bp / 2 / 100).toString()
  const paid = b.status === 'paid'
  const p = make(width, raster)

  p.align('center').bold().size(2, 2).println(o.name || '').size(1, 1).bold(false)
  const addr = [o.address, o.city].filter(Boolean).join(', ')
  if (addr) p.para(addr)
  if (o.phone) p.println('Ph: ' + o.phone)
  if (isTax && o.gstin) p.println('GSTIN: ' + o.gstin)
  if (o.fssai) p.println('FSSAI: ' + o.fssai)
  p.bold().println(isTax ? 'TAX INVOICE' : 'BILL OF SUPPLY').bold(false).align('left')
  p.rule()
  p.line('No: ' + b.invoice_no, when(b.paid_at || b.created_at))
  p.line(TYPE[detail.order_type] || '', detail.table_name ? 'Table: ' + detail.table_name : '')
  p.rule()

  p.bold().row3('Item', 'Qty', 'Amount').bold(false)
  for (const l of detail.lines || []) {
    p.row3(l.name, qtyText(l), money(l.unit_price * l.qty))
    printExtras(p, l, false) // add-on prices are already inside unit_price
  }
  p.rule()

  p.line('Subtotal', money(b.subtotal))
  if (b.discount_amount) p.line('Discount', '-' + money(b.discount_amount))
  if (b.loyalty_amount) p.line('Loyalty discount' + (b.loyalty_points ? ` (${b.loyalty_points} pts)` : ''), '-' + money(b.loyalty_amount))
  if (b.service_charge) p.line('Service Charge', money(b.service_charge))
  if (isTax) {
    p.line(`CGST @${half}%`, money(b.cgst))
    p.line(`SGST @${half}%`, money(b.sgst))
  }
  if (b.round_off) p.line('Round off', money(b.round_off))
  p.rule('=')
  p.bold().size(1, 2).line('TOTAL', rs(b.grand_total, raster)).size(1, 1).bold(false)
  p.rule('=')

  if (paid) {
    p.align('center').bold().println('** PAID **').bold(false).align('left')
    for (const pay of b.payments || []) p.line(METHOD[pay.method] || pay.method, money(pay.amount))
  } else if (o.upi_id) {
    p.align('center').bold().println('Scan to pay (UPI)').bold(false)
    p.qr(upiLink(o, b.grand_total, 'Bill ' + b.invoice_no), 6)
    p.println(o.upi_id).align('left')
  }
  if (detail.customer?.points_earned) p.align('center').println(`You earned ${detail.customer.points_earned} points. Balance: ${detail.customer.points}`)
  p.align('center').println('Thank you! Visit again.')
  if (isTax) p.println('SAC 996331 - Restaurant service')
  p.align('left')
  if (openDrawer) p.openDrawer()
  return p.cut()
}

// kot = KotView { no, items:[{name, qty, weight_g, note, variant_name, modifiers}], created_at }
export function kotToEscPos(kot, { width = 48, label = '', outletName = '', orderType = '', raster = false } = {}) {
  const p = make(width, raster)
  // header: time, KOT number, order type, table
  p.align('center')
  if (outletName) p.println(outletName)
  p.println(when(kot.created_at || new Date()))
  p.bold().size(1, 2).println('KOT - ' + (kot.no ?? kot.kot_no ?? '')).size(1, 1).bold(false)
  if (orderType) p.bold().println(TYPE[orderType] || orderType).bold(false)
  if (label) p.bold().size(1, 2).println(/^table/i.test(label) ? label : (orderType === 'dine_in' ? 'Table No: ' : '') + label).size(1, 1).bold(false)
  p.align('left').rule()

  // columns: Item | Qty. | Special Note
  const W = [0.46, 0.14, 0.4]
  p.bold().row([{ t: 'Item', w: W[0] }, { t: 'Qty.', w: W[1], a: 'right' }, { t: 'Special Note', w: W[2] }]).bold(false)
  p.rule()
  for (const l of (kot.items || []).filter((x) => !x.status || x.status === 'active')) {
    p.bold().row([{ t: l.name, w: W[0] }, { t: qtyText(l), w: W[1], a: 'right' }, { t: l.note || '', w: W[2] }]).bold(false)
    if (l.variant_name) p.row([{ t: '  ' + l.variant_name, w: 1 }])
    for (const m of l.modifiers || []) p.row([{ t: '  + ' + m.name, w: 1 }])
  }
  p.rule()
  return p.cut()
}

// slip = CancelSlip { kind, outlet, order_no, order_type, table_name, kot_nos, items, reason, by, at }
export function cancelSlipToEscPos(slip, { width = 48, raster = false } = {}) {
  const isKot = slip.kind === 'kot'
  const title = isKot ? `KOT #${(slip.kot_nos || []).join(', #')} CANCELLED` : 'ORDER CANCELLED'
  const p = make(width, raster)
  p.align('center').bold().size(1, 2).println(slip.outlet?.name || '').size(1, 1)
  p.println('*** ' + title + ' ***').bold(false).align('left')
  p.rule()
  p.line('Order #' + slip.order_no, when(slip.at))
  p.line(TYPE[slip.order_type] || '', slip.table_name ? 'Table: ' + slip.table_name : '')
  if (!isKot && (slip.kot_nos || []).length) p.println('KOT: #' + slip.kot_nos.join(', #'))
  p.rule()
  p.bold().row3('Item', 'Qty', '', 6, 0).bold(false)
  for (const l of slip.items || []) {
    p.row3(l.name + (l.note ? ` (${l.note})` : ''), qtyText(l), '', 6, 0)
    printExtras(p, l, false)
  }
  if (!(slip.items || []).length) p.println('No items.')
  p.rule()
  p.para('Reason: ' + (slip.reason || ''))
  p.para('Cancelled by: ' + (slip.by || ''))
  p.align('center').bold().size(1, 2).println('DO NOT PREPARE').size(1, 1).bold(false).align('left')
  return p.cut()
}
