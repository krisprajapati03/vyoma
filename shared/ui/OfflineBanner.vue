<script setup>
import { ref, onMounted, onBeforeUnmount } from 'vue'
const online = ref(navigator.onLine)
const waking = ref(false)
const set = () => { online.value = navigator.onLine }
const onWaking = (e) => { waking.value = !!e.detail }
onMounted(() => { window.addEventListener('online', set); window.addEventListener('offline', set); window.addEventListener('server-waking', onWaking) })
onBeforeUnmount(() => { window.removeEventListener('online', set); window.removeEventListener('offline', set); window.removeEventListener('server-waking', onWaking) })
</script>

<template>
  <div v-if="!online" class="offline">You are offline. Changes cannot be saved until the internet is back.</div>
  <div v-else-if="waking" class="offline">Server is starting up (about a minute). Please wait, your request will go through automatically.</div>
</template>

<style>
.offline {
  position: sticky; top: 0; z-index: 90; text-align: center; padding: 8px 12px; font-weight: 600;
  background: var(--c-primary); color: var(--c-on-primary);
}
</style>
