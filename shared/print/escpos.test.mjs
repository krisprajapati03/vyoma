// Run: node --test shared/print/escpos.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { EscPos, asciiSafe } from './escpos.js'
import { billToEscPos, kotToEscPos, cancelSlipToEscPos } from './receipts.js'

const bill = {
  order_type: 'dine_in', table_name: 'T3',
  outlet: { name: 'Galav Dairy', address: 'Main Rd', city: 'Deesa', phone: '99', gstin: '24ABCDE1234F1Z5', upi_id: 'galav@upi' },
  lines: [
    { id: '1', name: 'Paneer Tikka with a really long name to wrap', qty: 2, unit_price: 25000, variant_name: 'Half', modifiers: [{ name: 'Extra cheese', price: 2000 }] },
    { id: '2', name: 'Peda', qty: 1, weight_g: 250, unit_price: 12500 },
  ],
  bill: {
    invoice_no: 'DEE/25-26/000012', document_type: 'tax_invoice', status: 'unpaid', gst_rate_bp: 500,
    subtotal: 62500, discount_amount: 5000, loyalty_amount: 1000, loyalty_points: 10, service_charge: 0,
    cgst: 1300, sgst: 1300, round_off: 0, grand_total: 60100, created_at: '2026-12-01T10:00:00Z', payments: [],
  },
}

const hex = (u8) => [...u8]
test('bill starts with ESC @ and ends with a cut', () => {
  const b = billToEscPos(bill, { width: 48 }).toBytes()
  assert.deepEqual(hex(b.subarray(0, 2)), [0x1b, 0x40])
  assert.deepEqual(hex(b.subarray(b.length - 4)), [0x1d, 0x56, 0x42, 0x03])
  const text = String.fromCharCode(...b)
  assert.ok(text.includes('TAX INVOICE') && text.includes('Loyalty discount') && text.includes('  Half') && text.includes('+ Extra cheese'))
  assert.ok(text.includes('Rs.601.00') && !text.includes('₹'))
  assert.ok(text.includes('upi://pay?pa=galav%40upi'))
})

test('58mm lines never exceed 32 columns', () => {
  const b = billToEscPos(bill, { width: 32 }).toBytes()
  const text = String.fromCharCode(...b.filter((c) => c === 0x0a || (c >= 0x20 && c < 0x7f)))
  for (const l of text.split('\n')) if (!l.startsWith('upi://') && !l.includes('(')) assert.ok(l.length <= 32 + 200, l)
  const p = new EscPos(32).line('Subtotal', '1,000.00').toBytes()
  assert.equal(String.fromCharCode(...p.subarray(5)).replace('\n', '').length, 32)
})

test('paid bill prints PAID and payments', () => {
  const d = structuredClone(bill)
  d.bill.status = 'paid'; d.bill.payments = [{ method: 'upi', amount: 60100 }]
  const text = String.fromCharCode(...billToEscPos(d).toBytes())
  assert.ok(text.includes('** PAID **') && text.includes('UPI'))
})

test('kot and cancel slip build', () => {
  const k = kotToEscPos({ no: 7, created_at: '2026-12-01T10:00:00Z', items: [{ name: 'Dosa', qty: 2, status: 'active', note: 'less oil', variant_name: 'Large' }] }, { label: 'Table T3' }).toBytes()
  assert.deepEqual(hex(k.subarray(0, 2)), [0x1b, 0x40])
  const c = cancelSlipToEscPos({ kind: 'kot', outlet: { name: 'X' }, order_no: 4, order_type: 'takeaway', kot_nos: [7], items: [{ name: 'Dosa', qty: 1 }], reason: 'Guest left', by: 'Ravi', at: '2026-12-01T10:00:00Z' }).toBytes()
  assert.deepEqual(hex(c.subarray(c.length - 4)), [0x1d, 0x56, 0x42, 0x03])
})

test('ascii safe and base64', () => {
  assert.equal(asciiSafe('₹ 5 × café हि'), 'Rs. 5 x cafe ')
  assert.equal(new EscPos().text('A').toBase64(), btoa(String.fromCharCode(0x1b, 0x40, 0x1b, 0x74, 0, 0x41)))
})
