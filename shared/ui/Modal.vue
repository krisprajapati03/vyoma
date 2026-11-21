<script setup>
// Centered dialog on desktop, bottom sheet on phones.
import { onMounted, onBeforeUnmount } from 'vue'

defineProps({ title: String, wide: Boolean })
const emit = defineEmits(['close'])

const onKey = (e) => { if (e.key === 'Escape') emit('close') }
onMounted(() => { document.addEventListener('keydown', onKey); document.body.style.overflow = 'hidden' })
onBeforeUnmount(() => { document.removeEventListener('keydown', onKey); document.body.style.overflow = '' })
</script>

<template>
  <div class="overlay" @mousedown.self="emit('close')">
    <div class="sheet card" :class="{ wide }" role="dialog" aria-modal="true">
      <header class="head">
        <h2>{{ title }}</h2>
        <button class="btn btn-ghost btn-sm" aria-label="Close" @click="emit('close')">✕</button>
      </header>
      <div class="body"><slot /></div>
      <footer v-if="$slots.footer" class="foot"><slot name="footer" /></footer>
    </div>
  </div>
</template>

<style scoped>
.overlay {
  position: fixed; inset: 0; z-index: 60; background: var(--c-overlay);
  display: grid; place-items: center; grid-template-columns: minmax(0, 1fr); padding: 16px;
}
.sheet { width: min(520px, 100%); max-height: calc(100dvh - 32px); display: flex; flex-direction: column; box-shadow: 0 10px 40px var(--c-shadow); }
.sheet.wide { width: min(760px, 100%); }
.head { display: flex; align-items: center; justify-content: space-between; padding: 14px 16px; border-bottom: 1px solid var(--c-border); }
.body { padding: 16px; overflow: auto; }
.foot { display: flex; justify-content: flex-end; gap: 8px; padding: 12px 16px; border-top: 1px solid var(--c-border); padding-bottom: calc(12px + env(safe-area-inset-bottom)); }

@media (max-width: 640px) {
  .overlay { align-items: end; padding: 0; }
  .sheet { width: 100%; max-height: 92dvh; border-radius: 18px 18px 0 0; }
  .foot { flex-wrap: wrap; }
  .foot > * { flex: 1; }
}
</style>
