<script setup>
// One icon set for the CRM (Lucide outlines, 24 grid), one size, one stroke. The color is the text color around it.
defineProps({ name: { type: String, required: true }, size: { type: Number, default: 16 } })
const PATHS = {
  menu: ['M4 5h16', 'M4 12h16', 'M4 19h16'],
  back: ['m12 19-7-7 7-7', 'M19 12H5'],
  check: ['M20 6 9 17l-5-5'],
  x: ['M18 6 6 18', 'm6 6 12 12'],
  down: ['m6 9 6 6 6-6'],
  up: ['m18 15-6-6-6 6'],
  next: ['m9 18 6-6-6-6'],
  contrast: ['M12 18a6 6 0 0 0 0-12v12z', 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20z'],
}
</script>

<template>
  <svg class="icon" :width="size" :height="size" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path v-for="d in PATHS[name]" :key="d" :d="d" />
  </svg>
</template>

<style scoped>
.icon { flex-shrink: 0; display: block; }
</style>
