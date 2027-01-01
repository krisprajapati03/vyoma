<script setup>
import { QrCode } from '@lucide/vue'
const steps = [
  { title: 'Scan', text: 'Point your phone camera at the QR code on your table.' },
  { title: 'Choose', text: 'Browse the menu and pick your dishes.' },
  { title: 'Order', text: 'Place the order from your phone. The staff confirm it.' },
  { title: 'Pay', text: 'Ask for the bill and pay by UPI or at the counter.' },
]
</script>

<template>
  <main class="home">
    <div class="intro">
      <div class="finder" aria-hidden="true"><QrCode :size="72" :stroke-width="1.25" /><i class="beam" /></div>
      <h1>Scan the QR code on your table</h1>
      <p class="muted">Open your phone camera and point it at the code. The menu opens right away, with nothing to install.</p>
    </div>
    <ol class="steps">
      <li v-for="(s, n) in steps" :key="n"><span class="n">{{ n + 1 }}</span><div><b>{{ s.title }}</b><p class="muted">{{ s.text }}</p></div></li>
    </ol>
  </main>
</template>

<style scoped>
.home { min-height: 100dvh; max-width: 440px; margin: 0 auto; padding: 48px 24px 40px; display: flex; flex-direction: column; justify-content: center; gap: 40px; }
.intro { display: flex; flex-direction: column; gap: 12px; }
h1 { font-size: 34px; font-weight: 700; letter-spacing: -1.2px; line-height: 1.08; text-wrap: balance; }

.finder { position: relative; width: 136px; height: 136px; margin-bottom: 20px; display: grid; place-items: center; border: 2px solid var(--c-text); border-radius: 28px; overflow: hidden; }
.beam { position: absolute; left: 16px; right: 16px; top: 50%; height: 2px; border-radius: 2px; background: var(--c-text); box-shadow: 0 0 0 4px var(--c-surface); animation: beam 2.8s ease-in-out infinite alternate; }
@keyframes beam { from { transform: translateY(-46px); } to { transform: translateY(46px); } }

.steps { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--c-border); }
.steps li { display: flex; gap: 16px; padding: 16px 0; border-bottom: 1px solid var(--c-border); }
.steps b { font-size: 16px; letter-spacing: -.2px; }
.n { width: 28px; height: 28px; border-radius: 50%; border: 1px solid var(--c-border-strong); display: grid; place-items: center; font-size: 13px; font-weight: 600; flex-shrink: 0; }

@media (min-width: 900px) {
  .home { max-width: 960px; display: grid; grid-template-columns: 1fr 1fr; align-items: center; align-content: center; gap: 88px; }
  h1 { font-size: 46px; letter-spacing: -1.8px; }
}
</style>
