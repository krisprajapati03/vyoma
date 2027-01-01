<script setup>
// One full page of the guest's phone: dark header, rounded sheet, buttons fixed at the bottom. It covers the menu.
import { ref, onMounted } from 'vue'
import { ChevronLeft } from '@lucide/vue'
defineProps({ title: { type: String, required: true }, sub: { type: String, default: '' }, back: Boolean })
defineEmits(['back'])
const page = ref(null)
onMounted(() => page.value?.focus({ preventScroll: true })) // screen readers start at the new page
</script>

<template>
  <section ref="page" class="screen" role="dialog" aria-modal="true" :aria-label="title" tabindex="-1">
    <header class="top">
      <button v-if="back" class="ibtn" aria-label="Back" @click="$emit('back')"><ChevronLeft :size="22" /></button>
      <div class="grow"><h1>{{ title }}</h1><p v-if="sub">{{ sub }}</p></div>
      <slot name="right" />
    </header>
    <div class="paper">
      <div class="in"><slot /></div>
    </div>
    <footer v-if="$slots.foot" class="foot"><div><slot name="foot" /></div></footer>
  </section>
</template>

<style scoped>
.screen { position: fixed; inset: 0; z-index: 50; display: flex; flex-direction: column; background: var(--c-deep); animation: page .26s var(--qr-ease); }
@keyframes page { from { opacity: 0; transform: translateX(28px); } }
.top { flex-shrink: 0; width: 100%; max-width: 600px; margin: 0 auto; display: flex; align-items: center; gap: 12px; padding: calc(18px + env(safe-area-inset-top)) 20px 18px; color: var(--c-on-deep); }
.top h1 { font-size: 20px; overflow-wrap: anywhere; }
.top p { margin-top: 2px; font-size: 13px; color: var(--c-on-deep-muted); }
.paper { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; background: var(--c-bg); border-radius: 28px 28px 0 0; }
.in { max-width: 600px; margin: 0 auto; padding: 20px; display: flex; flex-direction: column; gap: 14px; }
.foot { flex-shrink: 0; position: relative; margin-top: -1px; background: var(--c-bg); padding: 12px 20px calc(20px + env(safe-area-inset-bottom)); }
.foot > div { max-width: 560px; margin: 0 auto; display: flex; flex-direction: column; gap: 10px; }
</style>
