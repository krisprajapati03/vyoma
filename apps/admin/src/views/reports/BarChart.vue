<script setup>
// Plain inline-SVG bar chart, colors from the palette variables only. items: [{ label, value, title? }]
import { computed } from 'vue'
const props = defineProps({
  items: { type: Array, required: true },
  height: { type: Number, default: 150 },
  format: { type: Function, default: (v) => String(v) },
  highlight: { type: Number, default: -1 }, // index drawn in the strong color, others muted (-1 = all strong)
})
const n = computed(() => props.items.length)
const max = computed(() => Math.max(0, ...props.items.map((i) => i.value)))
const every = computed(() => (n.value <= 8 ? 1 : n.value <= 14 ? 2 : n.value <= 24 ? 3 : n.value <= 31 ? 5 : Math.ceil(n.value / 8)))
const bars = computed(() => props.items.map((it, i) => {
  const h = it.value > 0 && max.value > 0 ? Math.max(2, (it.value / max.value) * 96) : 0
  return { x: i * 10 + 1, y: 100 - h, h, it, i }
}))
</script>

<template>
  <div class="chart">
    <svg :viewBox="`0 0 ${n * 10} 100`" preserveAspectRatio="none" :style="{ height: height + 'px' }" role="img" aria-label="Bar chart">
      <line x1="0" :x2="n * 10" y1="99.5" y2="99.5" class="axis" vector-effect="non-scaling-stroke" />
      <rect v-for="b in bars" :key="b.i" :x="b.x" :y="b.y" width="8" :height="b.h" class="bar" :class="{ dim: highlight >= 0 && highlight !== b.i }">
        <title>{{ b.it.title || `${b.it.label}: ${format(b.it.value)}` }}</title>
      </rect>
    </svg>
    <div class="labels">
      <span v-for="(it, i) in items" :key="i" class="slot"><i v-if="i % every === 0">{{ it.label }}</i></span>
    </div>
    <div class="small muted peak">Highest bar: {{ format(max) }}</div>
  </div>
</template>

<style scoped>
.chart { width: 100%; }
svg { width: 100%; display: block; }
.axis { stroke: var(--c-border-strong); stroke-width: 1; }
.bar { fill: var(--c-primary); }
.bar.dim { fill: var(--c-border-strong); }
.labels { display: flex; margin-top: 4px; }
.slot { flex: 1; position: relative; height: 16px; min-width: 0; }
.slot i { position: absolute; left: 50%; transform: translateX(-50%); font-style: normal; font-size: 10px; color: var(--c-text-muted); white-space: nowrap; }
.peak { margin-top: 4px; }
</style>
