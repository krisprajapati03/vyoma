<script setup>
import { ScanLine, Smartphone, UtensilsCrossed, Receipt } from '@lucide/vue'
const steps = [
  { icon: ScanLine, text: 'Scan the QR code on your table' },
  { icon: UtensilsCrossed, text: 'Pick your dishes from the menu' },
  { icon: Smartphone, text: 'Place the order from your phone' },
  { icon: Receipt, text: 'Get the bill and pay by UPI' },
]
</script>

<template>
  <div class="wrap">
    <div class="box">
      <span class="big"><ScanLine :size="44" /></span>
      <h1>Scan the QR code on your table</h1>
      <p class="muted">Open your phone camera and point it at the QR code to see the menu and order.</p>
      <ol class="how">
        <li v-for="(s, n) in steps" :key="n"><span class="ic"><component :is="s.icon" :size="18" /></span>{{ s.text }}</li>
      </ol>
    </div>
  </div>
</template>

<style scoped>
.wrap { min-height: 100dvh; display: grid; place-items: center; padding: 16px; }
.box { width: 100%; max-width: 400px; padding: 28px 22px; display: flex; flex-direction: column; align-items: center; gap: 12px; text-align: center; background: var(--c-surface); border: 1px solid var(--c-border); border-radius: 22px; box-shadow: 0 1px 2px var(--c-shadow); }
.big { width: 84px; height: 84px; border-radius: 24px; background: var(--c-active); color: var(--c-on-active); display: grid; place-items: center; }
h1 { font-size: 22px; letter-spacing: -.3px; }
.how { list-style: none; margin: 8px 0 0; padding: 0; display: flex; flex-direction: column; gap: 10px; width: 100%; text-align: left; }
.how li { display: flex; align-items: center; gap: 12px; padding: 10px 12px; border-radius: 12px; background: var(--c-surface-alt); border: 1px solid var(--c-border); font-weight: 500; }
.ic { width: 34px; height: 34px; border-radius: 10px; background: var(--c-secondary); display: grid; place-items: center; flex-shrink: 0; }
</style>
