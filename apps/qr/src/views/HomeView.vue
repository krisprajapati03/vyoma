<script setup>
import { QrCode, HandPlatter, BookOpen, Receipt } from '@lucide/vue'
const steps = [
  { icon: QrCode, title: 'Scan', text: 'The menu opens for your table.' },
  { icon: BookOpen, title: 'Choose', text: 'Look through the menu and pick your dishes.' },
  { icon: HandPlatter, title: 'Order', text: 'Place the order from your phone and follow it there.' },
  { icon: Receipt, title: 'Pay', text: 'By UPI, or at the counter.' },
]
</script>

<template>
  <main class="home">
    <div class="intro">
      <div class="finder" aria-hidden="true"><QrCode :size="132" :stroke-width="1.1" /><i class="beam" /></div>
      <h1>Scan to see the menu</h1>
      <p>Point your phone camera at the code on your table. There is nothing to install.</p>
    </div>
    <div class="sheet">
      <ol>
        <li v-for="s in steps" :key="s.title"><span class="ibox"><component :is="s.icon" :size="23" /></span><div><b>{{ s.title }}</b><p class="muted">{{ s.text }}</p></div></li>
      </ol>
    </div>
  </main>
</template>

<style scoped>
.home { min-height: 100dvh; display: flex; flex-direction: column; background: var(--c-deep); color: var(--c-on-deep); }
.intro { padding: calc(40px + env(safe-area-inset-top)) 28px 28px; display: flex; flex-direction: column; align-items: center; gap: 14px; text-align: center; }
.intro p { max-width: 340px; color: var(--c-on-deep-muted); }
#app h1 { font-size: 30px; margin-top: 10px; text-wrap: balance; }
.finder { position: relative; width: 190px; height: 190px; display: grid; place-items: center; border-radius: 28px; overflow: hidden; background: var(--c-paper); color: var(--c-deep); }
.beam { position: absolute; left: 20px; right: 20px; top: 50%; height: 3px; border-radius: 3px; background: var(--c-active); animation: beam 2.8s ease-in-out infinite alternate; }
@keyframes beam { from { transform: translateY(-70px); } to { transform: translateY(70px); } }
.sheet { flex: 1; border-radius: 28px 28px 0 0; background: var(--c-bg); color: var(--c-text); padding: 28px 24px calc(28px + env(safe-area-inset-bottom)); }
ol { list-style: none; margin: 0 auto; padding: 0; max-width: 420px; display: flex; flex-direction: column; gap: 18px; }
li { display: flex; align-items: center; gap: 16px; }
li b { font-size: 17px; }
@media (min-width: 900px) {
  .home { flex-direction: row; }
  .intro { flex: 1; justify-content: center; }
  .sheet { display: flex; flex-direction: column; justify-content: center; border-radius: 28px 0 0 28px; }
}
</style>
