<script setup>
// Row of headline numbers. tiles: [{ label, value, sub? }]
defineProps({ tiles: { type: Array, required: true } })
</script>

<template>
  <div class="tiles">
    <div v-for="t in tiles" :key="t.label" class="card tile">
      <div class="small muted">{{ t.label }}</div>
      <div class="val">{{ t.value }}</div>
      <div v-if="t.sub" class="small muted">{{ t.sub }}</div>
    </div>
  </div>
</template>

<style scoped>
.tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 10px; }
.tile { padding: 12px 14px; display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.val { font-size: 20px; font-weight: 800; overflow-wrap: anywhere; }
</style>
