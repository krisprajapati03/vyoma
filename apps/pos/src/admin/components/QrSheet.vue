<script setup>
// Printable QR cards for tables. The QR holds a long random token (never the table number),
// so guests cannot guess another table. Regenerate a token if a photo of a QR leaks.
import { ref, watchEffect } from 'vue'
import QRCode from 'qrcode'
import Modal from '@shared/ui/Modal.vue'

const props = defineProps({ tables: { type: Array, required: true }, outlet: { type: String, default: '' } })
const emit = defineEmits(['close', 'regenerate'])

// where the customer app lives (set VITE_QR_BASE_URL in production)
const base = import.meta.env.VITE_QR_BASE_URL || `${location.protocol}//${location.hostname}:5176`
const urlOf = (t) => `${base}/t/${t.qr_token}`

const print = () => window.print()
const svgs = ref({})
watchEffect(async () => {
  const out = {}
  for (const t of props.tables) out[t.id] = await QRCode.toString(urlOf(t), { type: 'svg', margin: 1, errorCorrectionLevel: 'M' })
  svgs.value = out
})
</script>

<template>
  <Modal :title="tables.length === 1 ? `QR for table ${tables[0].name}` : 'Table QR codes'" wide @close="emit('close')">
    <p class="hint no-print">Print and place one on each table. Guests scan it, the waiter approves them, and they can order from their phone.</p>
    <div id="qr-print-area" class="sheet">
      <div v-for="t in tables" :key="t.id" class="qrcard">
        <div class="bold">{{ outlet }}</div>
        <div class="tn">Table {{ t.name }}</div>
        <div class="img" v-html="svgs[t.id]" />
        <div class="small">Scan to see the menu and order</div>
        <button v-if="tables.length === 1" class="btn btn-ghost btn-sm no-print" @click="emit('regenerate', t)">Make a new QR (old one stops working)</button>
      </div>
    </div>
    <template #footer>
      <button class="btn btn-outline" @click="emit('close')">Close</button>
      <button class="btn" @click="print">Print</button>
    </template>
  </Modal>
</template>

<style scoped>
.sheet { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 14px; margin-top: 8px; }
.qrcard {
  display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 14px; text-align: center;
  background: var(--c-paper); color: var(--c-paper-ink); border: 1px solid var(--c-border-strong); border-radius: 12px; break-inside: avoid;
}
.tn { font-size: 22px; font-weight: 800; }
.img { width: 160px; height: 160px; }
.img :deep(svg) { width: 100%; height: 100%; display: block; }
</style>

<style>
@media print {
  body:has(#qr-print-area) * { visibility: hidden; }
  body:has(#qr-print-area) #qr-print-area, body:has(#qr-print-area) #qr-print-area * { visibility: visible; }
  #qr-print-area { position: absolute; left: 0; top: 0; width: 100%; grid-template-columns: repeat(3, 1fr) !important; }
  .no-print { display: none !important; }
}
</style>
