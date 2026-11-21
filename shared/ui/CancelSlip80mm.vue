<script setup>
/**
 * 80mm (3 inch) cancel slip: printed when a KOT or a whole order is cancelled.
 * The server builds the slip from the saved data (CancelSlip). Paper colors come from the palette file.
 */
import { computed } from 'vue'
import { formatWeight } from '../api/weight.js'

const props = defineProps({ slip: { type: Object, required: true } })
const emit = defineEmits(['close'])

const s = computed(() => props.slip)
const isKot = computed(() => s.value.kind === 'kot')
const title = computed(() => (isKot.value ? `KOT #${s.value.kot_nos.join(', #')} CANCELLED` : 'ORDER CANCELLED'))
const typeLabel = computed(() => ({ dine_in: 'Dine In', takeaway: 'Takeaway', delivery: 'Delivery' }[s.value.order_type]))
const when = computed(() => new Date(s.value.at).toLocaleString('en-IN', { dateStyle: 'short', timeStyle: 'short' }))
const print = () => window.print()
</script>

<template>
  <div class="overlay" @click.self="emit('close')">
    <div class="dialog">
      <div class="bar">
        <strong>{{ isKot ? 'KOT cancelled' : 'Order cancelled' }}</strong>
        <span class="spacer" />
        <button class="btn btn-outline btn-sm" @click="emit('close')">Close</button>
        <button class="btn btn-sm" @click="print">Print</button>
      </div>

      <div class="scroll">
        <div class="paper" id="print-area">
          <div class="center bold big">{{ s.outlet.name }}</div>
          <div class="center bold mt">*** {{ title }} ***</div>
          <hr />
          <div class="between small"><span>Order #{{ s.order_no }}</span><span>{{ when }}</span></div>
          <div class="between small"><span>{{ typeLabel }}</span><span v-if="s.table_name">Table: {{ s.table_name }}</span></div>
          <div v-if="!isKot && s.kot_nos.length" class="small">KOT: #{{ s.kot_nos.join(', #') }}</div>
          <hr />

          <div class="item head"><span class="n">Item</span><span class="q">Qty</span></div>
          <div v-for="l in s.items" :key="l.id" class="item">
            <span class="n">{{ l.name }}<span v-if="l.note" class="small"> ({{ l.note }})</span></span>
            <span class="q">{{ l.weight_g ? formatWeight(l.weight_g) : l.qty }}</span>
          </div>
          <div v-if="!s.items.length" class="small">No items.</div>
          <hr class="solid" />

          <div class="small"><b>Reason:</b> {{ s.reason }}</div>
          <div class="small"><b>Cancelled by:</b> {{ s.by }}</div>
          <div class="center bold mt">DO NOT PREPARE</div>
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
.mt { margin-top: 6px; }
.between { display: flex; justify-content: space-between; gap: 8px; }
hr { border: 0; border-top: 1px dashed var(--c-paper-ink); margin: 6px 0; }
hr.solid { border-top-style: solid; }
.item { display: grid; grid-template-columns: 1fr 56px; gap: 4px; }
.item .q { text-align: center; }
.item.head { font-weight: 700; }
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
