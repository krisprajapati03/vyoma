<script setup>
// One order sent from the table: its number, where it is now, and the dishes.
import { formatWeight } from '@shared/api/weight'
import { lineExtras } from '@shared/api/lineText'
import { rupees } from '../rupees'
defineProps({ order: { type: Object, required: true } })
const badge = { pending_approval: ['With the staff', 'warn'], new: ['Sent', ''], preparing: ['Cooking', 'warn'], ready: ['Ready', 'ok'], served: ['Served', 'ok'] }
</script>

<template>
  <article class="ord kard">
    <div class="h"><b class="grow">Order #{{ order.no }}</b><span class="pill" :class="badge[order.status]?.[1]" aria-live="polite">{{ badge[order.status]?.[0] || order.status }}</span></div>
    <ul>
      <li v-for="(it, n) in order.items" :key="n" :class="{ void: it.status === 'void' }">
        <span class="q">{{ it.weight_g ? formatWeight(it.weight_g) : it.qty + ' ×' }}</span>
        <span class="grow">{{ it.name }}<small v-if="lineExtras(it)">{{ lineExtras(it) }}</small></span>
      </li>
    </ul>
    <slot />
    <div v-if="order.paid" class="line total"><span class="grow">Paid</span><span>{{ rupees(order.paid) }}</span></div>
  </article>
</template>

<style scoped>
.ord { padding: 14px 18px; }
.h { display: flex; align-items: center; gap: 10px; }
ul { list-style: none; margin: 0; padding: 6px 0 0; }
li { display: flex; gap: 10px; padding: 6px 0; }
small { display: block; font-size: 13px; color: var(--c-text-muted); }
.void { text-decoration: line-through; color: var(--c-text-muted); }
</style>
