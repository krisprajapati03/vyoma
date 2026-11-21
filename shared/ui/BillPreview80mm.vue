<script setup>
/**
 * 80mm (3 inch) thermal bill. Paper colors come from the palette file (--c-paper / --c-paper-ink).
 * Shows a saved bill (BillDetail from the server). Printing uses the browser dialog for now.
 */
import { computed } from 'vue'
import { formatINR } from '../api/money.js'
import { formatWeight } from '../api/weight.js'
import UpiQr from './UpiQr.vue'

const props = defineProps({ detail: { type: Object, required: true } })
const emit = defineEmits(['close'])

const b = computed(() => props.detail.bill)
const o = computed(() => props.detail.outlet)
const isTax = computed(() => b.value.document_type === 'tax_invoice')
const half = computed(() => (b.value.gst_rate_bp / 2 / 100).toString())
const paid = computed(() => b.value.status === 'paid')
const typeLabel = computed(() => ({ dine_in: 'Dine In', takeaway: 'Takeaway', delivery: 'Delivery' }[props.detail.order_type]))
const when = computed(() => new Date(b.value.paid_at || b.value.created_at).toLocaleString('en-IN', { dateStyle: 'short', timeStyle: 'short' }))
const money = (p) => formatINR(p).replace('₹', '')
const print = () => window.print()
const method = (m) => ({ cash: 'Cash', upi: 'UPI', card: 'Card', other: 'Other' }[m] || m)
</script>

<template>
  <div class="overlay" @click.self="emit('close')">
    <div class="dialog">
      <div class="bar">
        <strong>Bill {{ b.invoice_no }}</strong>
        <span class="spacer" />
        <button class="btn btn-outline btn-sm" @click="emit('close')">Close</button>
        <button class="btn btn-sm" @click="print">Print</button>
      </div>

      <slot name="below" />

      <div class="scroll">
        <div class="paper" id="print-area">
          <div class="center bold big">{{ o.name }}</div>
          <div class="center small">{{ [o.address, o.city].filter(Boolean).join(', ') }}</div>
          <div v-if="o.phone" class="center small">Ph: {{ o.phone }}</div>
          <div v-if="isTax && o.gstin" class="center small">GSTIN: {{ o.gstin }}</div>
          <div v-if="o.fssai" class="center small">FSSAI: {{ o.fssai }}</div>
          <div class="center bold mt">{{ isTax ? 'TAX INVOICE' : 'BILL OF SUPPLY' }}</div>
          <hr />
          <div class="between small"><span>No: {{ b.invoice_no }}</span><span>{{ when }}</span></div>
          <div class="between small"><span>{{ typeLabel }}</span><span v-if="detail.table_name">Table: {{ detail.table_name }}</span></div>
          <hr />

          <div class="item head"><span class="n">Item</span><span class="q">Qty</span><span class="a">Amount</span></div>
          <div v-for="l in detail.lines" :key="l.id" class="item">
            <span class="n">{{ l.name }}</span>
            <span class="q">{{ l.weight_g ? formatWeight(l.weight_g) : l.qty }}</span>
            <span class="a">{{ money(l.unit_price * l.qty) }}</span>
          </div>
          <hr />

          <div class="between"><span>Subtotal</span><span>{{ money(b.subtotal) }}</span></div>
          <div v-if="b.discount_amount" class="between"><span>Discount</span><span>-{{ money(b.discount_amount) }}</span></div>
          <div v-if="b.service_charge" class="between"><span>Service Charge</span><span>{{ money(b.service_charge) }}</span></div>
          <template v-if="isTax">
            <div class="between small"><span>CGST @{{ half }}%</span><span>{{ money(b.cgst) }}</span></div>
            <div class="between small"><span>SGST @{{ half }}%</span><span>{{ money(b.sgst) }}</span></div>
          </template>
          <div v-if="b.round_off" class="between small"><span>Round off</span><span>{{ money(b.round_off) }}</span></div>
          <hr class="solid" />
          <div class="between bold big"><span>TOTAL</span><span>{{ formatINR(b.grand_total) }}</span></div>
          <hr class="solid" />

          <template v-if="paid">
            <div class="center bold">** PAID **</div>
            <div v-for="(p, i) in b.payments" :key="i" class="between small"><span>{{ method(p.method) }}<span v-if="p.reference"> ({{ p.reference }})</span></span><span>{{ money(p.amount) }}</span></div>
          </template>
          <div v-else-if="o.upi_id" class="qr">
            <div class="center bold small">Scan to pay (UPI)</div>
            <UpiQr :upi-id="o.upi_id" :name="o.name" :amount="b.grand_total" :note="'Bill ' + b.invoice_no" :size="128" />
            <div class="center small">{{ o.upi_id }}</div>
          </div>
          <div class="center small mt">Thank you! Visit again.</div>
          <div v-if="isTax" class="center tiny">SAC 996331 · Restaurant service</div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.overlay { position: fixed; inset: 0; background: var(--c-overlay); display: grid; place-items: center; grid-template-columns: minmax(0, 1fr); z-index: 80; padding: 12px; }
.dialog { background: var(--c-surface); border-radius: 12px; max-height: 94dvh; display: flex; flex-direction: column; width: min(420px, 100%); min-width: 0; }
.bar { display: flex; align-items: center; gap: 8px; padding: 10px 14px; border-bottom: 1px solid var(--c-border); }
.scroll { overflow: auto; padding: 16px; background: var(--c-bg); display: flex; justify-content: center; }

/* the paper: 80mm wide, ~72mm printable */
.paper {
  width: 80mm; max-width: 100%; padding: 4mm; background: var(--c-paper); color: var(--c-paper-ink);
  font-family: 'Courier New', ui-monospace, monospace; font-size: 12px; line-height: 1.35; box-shadow: 0 2px 8px var(--c-shadow);
}
.center { text-align: center; }
.bold { font-weight: 700; }
.big { font-size: 15px; }
.small { font-size: 11px; }
.tiny { font-size: 9px; }
.mt { margin-top: 6px; }
.between { display: flex; justify-content: space-between; gap: 8px; }
hr { border: 0; border-top: 1px dashed var(--c-paper-ink); margin: 6px 0; }
hr.solid { border-top-style: solid; }
.item { display: grid; grid-template-columns: 1fr 46px 64px; gap: 4px; }
.item .q { text-align: center; }
.item .a { text-align: right; }
.item.head { font-weight: 700; }
.qr { display: flex; flex-direction: column; align-items: center; gap: 4px; margin-top: 6px; }
</style>

<style>
/* print only the paper, at 80mm */
@media print {
  @page { size: 80mm auto; margin: 0; }
  body * { visibility: hidden; }
  #print-area, #print-area * { visibility: visible; }
  #print-area { position: absolute; left: 0; top: 0; width: 80mm; box-shadow: none !important; }
}
</style>
