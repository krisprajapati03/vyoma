<script setup>
import { ref, onMounted, onBeforeUnmount } from 'vue'
const online = ref(navigator.onLine)
const set = () => { online.value = navigator.onLine }
onMounted(() => { window.addEventListener('online', set); window.addEventListener('offline', set) })
onBeforeUnmount(() => { window.removeEventListener('online', set); window.removeEventListener('offline', set) })
</script>

<template>
  <div v-if="!online" class="offline">You are offline. Changes cannot be saved until the internet is back.</div>
</template>

<style>
.offline {
  position: sticky; top: 0; z-index: 90; text-align: center; padding: 8px 12px; font-weight: 600;
  background: var(--c-primary); color: var(--c-on-primary);
}
</style>
