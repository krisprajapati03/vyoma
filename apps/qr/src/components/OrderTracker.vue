<script setup>
// Live progress of one order: Sent -> Cooking -> Ready -> Served.
import { computed } from 'vue'
import { Check, Clock, ChefHat, BellRing, UtensilsCrossed } from '@lucide/vue'
import { formatWeight } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'

const props = defineProps({ order: { type: Object, required: true } })
const steps = [
  { key: 'new', label: 'Sent', icon: Check },
  { key: 'preparing', label: 'Cooking', icon: ChefHat },
  { key: 'ready', label: 'Ready', icon: BellRing },
  { key: 'served', label: 'Served', icon: UtensilsCrossed },
]
const idx = computed(() => steps.findIndex((s) => s.key === props.order.status))
const waiting = computed(() => props.order.status === 'pending_approval')
const text = { pending_approval: 'Waiting for the staff to confirm', new: 'Sent to the kitchen', preparing: 'Your food is being cooked', ready: 'Ready, on its way to you', served: 'Enjoy your meal' }
</script>

<template>
  <div class="trk">
    <div class="top">
      <b>Order #{{ order.no }}</b>
      <span class="state"><Clock v-if="waiting" :size="14" />{{ text[order.status] || order.status }}</span>
    </div>
    <ol v-if="!waiting" class="steps" aria-label="Order progress">
      <li v-for="(s, n) in steps" :key="s.key" :class="{ done: n < idx, now: n === idx }">
        <span class="ic"><component :is="s.icon" :size="14" /></span><span class="lb">{{ s.label }}</span>
      </li>
    </ol>
    <ul class="its">
      <li v-for="(it, n) in order.items" :key="n" :class="{ void: it.status === 'void' }">
        <span class="q">{{ it.weight_g ? formatWeight(it.weight_g) : it.qty + '×' }}</span>
        <span>{{ it.name }}<span v-if="lineExtras(it)" class="muted"> · {{ lineExtras(it) }}</span></span>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.trk { border: 1px solid var(--c-border); border-radius: 14px; padding: 12px; display: flex; flex-direction: column; gap: 10px; background: var(--c-surface-alt); }
.top { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.state { font-size: 12px; font-weight: 600; color: var(--c-text-muted); display: inline-flex; align-items: center; gap: 4px; text-align: right; }
.steps { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(4, 1fr); gap: 4px; }
.steps li { display: flex; flex-direction: column; align-items: center; gap: 4px; font-size: 11px; color: var(--c-text-faint); position: relative; }
.steps li:not(:last-child)::after { content: ''; position: absolute; top: 14px; left: calc(50% + 18px); right: calc(-50% + 18px); height: 2px; background: var(--c-border-strong); }
.steps li.done:not(:last-child)::after { background: var(--c-active); }
.ic { width: 28px; height: 28px; border-radius: 50%; display: grid; place-items: center; border: 2px solid var(--c-border-strong); background: var(--c-surface); }
.done .ic { background: var(--c-active); color: var(--c-on-active); border-color: var(--c-active); }
.now .ic { border-color: var(--c-active); color: var(--c-text); animation: pulse 1.6s infinite; }
.now, .done { color: var(--c-text); font-weight: 600; }
@keyframes pulse { 0% { box-shadow: 0 0 0 0 var(--c-border-strong); } 100% { box-shadow: 0 0 0 8px transparent; } }
.its { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 3px; font-size: 13px; }
.its li { display: flex; gap: 8px; }
.q { font-weight: 700; min-width: 28px; }
.void { text-decoration: line-through; color: var(--c-text-faint); }
.muted { color: var(--c-text-muted); }
@media (prefers-reduced-motion: reduce) { .now .ic { animation: none; } }
</style>
