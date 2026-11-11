<script setup>
// A UPI QR with the amount already filled in (the customer cannot mistype it).
import { ref, watchEffect } from 'vue'
import QRCode from 'qrcode'

const props = defineProps({
  upiId: String, name: String, amount: Number, note: String, size: { type: Number, default: 160 },
})
const svg = ref('')

watchEffect(async () => {
  if (!props.upiId || !props.amount) { svg.value = ''; return }
  const link = `upi://pay?pa=${encodeURIComponent(props.upiId)}&pn=${encodeURIComponent(props.name || '')}` +
    `&am=${(props.amount / 100).toFixed(2)}&tn=${encodeURIComponent(props.note || 'Bill')}&cu=INR`
  svg.value = await QRCode.toString(link, { type: 'svg', margin: 0, errorCorrectionLevel: 'M' })
})
</script>

<template>
  <div v-if="svg" class="upiqr" :style="{ width: size + 'px', height: size + 'px' }" v-html="svg" />
</template>

<style scoped>
/* a QR must stay black on white to scan, so it uses the paper colors */
.upiqr { padding: 8px; background: var(--c-paper); color: var(--c-paper-ink); border-radius: 8px; box-sizing: content-box; }
.upiqr :deep(svg) { width: 100%; height: 100%; display: block; }
</style>
