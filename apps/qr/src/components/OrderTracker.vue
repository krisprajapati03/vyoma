<script setup>
// Live progress of one order: Sent -> Cooking -> Ready -> Served.
import { computed } from 'vue'
import { Clock } from '@lucide/vue'
import { formatINR } from '@shared/api/money'
import { formatWeight } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'

const props = defineProps({ order: { type: Object, required: true } })
const steps = [
  { key: 'new', label: 'Sent' },
  { key: 'preparing', label: 'Cooking' },
  { key: 'ready', label: 'Ready' },
  { key: 'served', label: 'Served' },
]
const idx = computed(() => steps.findIndex((s) => s.key === props.order.status))
const waiting = computed(() => props.order.status === 'pending_approval')
const text = { pending_approval: 'Waiting for the staff to confirm', new: 'Sent to the kitchen', preparing: 'Your food is being cooked', ready: 'Your order is ready', served: 'Enjoy your meal' }
</script>

<template>
  <article class="trk">
    <div>
      <div class="no muted">Order #{{ order.no }}<span v-if="order.paid"> · {{ formatINR(order.paid) }} paid</span></div>
      <div class="state" aria-live="polite"><Clock v-if="waiting" :size="16" />{{ text[order.status] || order.status }}</div>
    </div>
    <ol v-if="!waiting" class="steps" aria-label="Order progress">
      <li v-for="(s, n) in steps" :key="s.key" :class="{ done: n < idx, now: n === idx, last: n === steps.length - 1 }" :aria-current="n === idx ? 'step' : undefined"><i />{{ s.label }}</li>
    </ol>
    <ul class="its">
      <li v-for="(it, n) in order.items" :key="n" :class="{ void: it.status === 'void' }">
        <span class="q">{{ it.weight_g ? formatWeight(it.weight_g) : it.qty + ' ×' }}</span>
        <span>{{ it.name }}<span v-if="lineExtras(it)" class="muted"> · {{ lineExtras(it) }}</span></span>
      </li>
    </ul>
  </article>
</template>

<style scoped>
.trk { display: flex; flex-direction: column; gap: 14px; padding: 16px 0; border-top: 1px solid var(--c-border); }
.trk:last-child { padding-bottom: 0; }
.no { font-size: 13px; }
.state { font-size: 16px; font-weight: 600; letter-spacing: -.2px; display: flex; align-items: center; gap: 6px; }
.steps { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; }
.steps li { display: flex; flex-direction: column; gap: 6px; font-size: 12px; color: var(--c-text-muted); }
.steps i { height: 4px; border-radius: 4px; background: var(--c-border-strong); overflow: hidden; position: relative; }
.done i, .now i { background: var(--c-active); }
.steps .now { color: var(--c-text); font-weight: 600; }
.now:not(.last) i::after { content: ''; position: absolute; inset: 0; background: var(--c-surface); opacity: .55; transform: translateX(-100%); animation: sweep 1.8s ease-in-out infinite; }
@keyframes sweep { to { transform: translateX(100%); } }
.its { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; font-size: 14px; }
.its li { display: flex; gap: 8px; }
.q { min-width: 28px; color: var(--c-text-muted); white-space: nowrap; }
.void { text-decoration: line-through; color: var(--c-text-muted); }
</style>
