<script setup>
import { useToast } from '../stores/toast.js'
const toast = useToast()
</script>

<template>
  <div class="toasts" aria-live="polite">
    <div v-for="t in toast.items" :key="t.id" class="toast" :class="t.kind">{{ t.text }}</div>
  </div>
</template>

<style scoped>
.toasts {
  position: fixed; left: 50%; transform: translateX(-50%); bottom: calc(16px + env(safe-area-inset-bottom));
  z-index: 100; display: flex; flex-direction: column; gap: 8px; width: min(420px, calc(100% - 24px)); pointer-events: none;
}
.toast {
  padding: 12px 16px; border-radius: 12px; font-weight: 600; box-shadow: 0 6px 24px var(--c-shadow);
  background: var(--c-primary); color: var(--c-on-primary); border: 1px solid var(--c-primary);
}
.toast.error { background: var(--c-surface); color: var(--c-text); border: 2px solid var(--c-text); }
.toast.error::before { content: '! '; font-weight: 800; }
.toast.ok::before { content: '✓ '; }
</style>
