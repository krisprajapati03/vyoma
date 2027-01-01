<script setup>
// FSSAI food marks: green dot = veg, red triangle = non-veg, amber dot = egg (colors come from palette.js)
defineProps({ type: { type: String, required: true } })
</script>

<template>
  <span v-if="type !== 'none'" class="mark" :class="type" role="img" :aria-label="type === 'non_veg' ? 'Non-veg' : type === 'egg' ? 'Contains egg' : 'Veg'"><i /></span>
</template>

<style scoped>
.mark { flex-shrink: 0; width: 15px; height: 15px; border: 2px solid var(--c-veg-mark); display: inline-grid; place-items: center; border-radius: 4px; background: var(--c-surface); }
.mark i { width: 6px; height: 6px; border-radius: 50%; background: var(--c-veg-mark); }
.mark.non_veg { border-color: var(--c-non-veg-mark); }
.mark.non_veg i { width: 7px; background: var(--c-non-veg-mark); border-radius: 0; clip-path: polygon(50% 0, 100% 100%, 0 100%); }
.mark.egg { border-color: var(--c-egg-mark); }
.mark.egg i { background: var(--c-egg-mark); }
</style>
