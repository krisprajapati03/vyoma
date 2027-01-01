<script setup>
// "Where you are" line at the top of a page.
defineProps({ at: { type: Number, required: true }, payFirst: Boolean })
const later = ['Table', 'Order', 'Cooking', 'Ready', 'Bill'], first = ['Order', 'Pay', 'Cooking', 'Ready']
</script>

<template>
  <ol class="steps" aria-label="Where you are">
    <li v-for="(t, n) in payFirst ? first : later" :key="t" :class="{ done: n < at, now: n === at }" :aria-current="n === at ? 'step' : undefined"><i />{{ t }}</li>
  </ol>
</template>

<style scoped>
.steps { list-style: none; margin: 0; padding: 0; display: flex; gap: 6px; }
li { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 7px; font-size: 13px; font-weight: 500; color: var(--c-text-muted); }
i { height: 6px; border-radius: 9px; background: var(--c-border); transition: background .3s; }
.done i { background: var(--c-bright); }
.now i { background: var(--c-active); }
.done, .now { color: var(--c-text); }
.now { font-weight: 700; }
</style>
