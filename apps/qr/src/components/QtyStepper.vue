<script setup>
import { Minus, Plus } from '@lucide/vue'
defineProps({ qty: { type: Number, required: true }, name: { type: String, required: true } })
defineEmits(['inc', 'dec'])
</script>

<template>
  <div class="stepper">
    <button type="button" :aria-label="'Remove one ' + name" @click="$emit('dec')"><Minus :size="17" :stroke-width="2.4" /></button>
    <b aria-live="polite">{{ qty }}</b>
    <button type="button" :aria-label="'Add one more ' + name" @click="$emit('inc')"><Plus :size="17" :stroke-width="2.4" /></button>
  </div>
</template>

<style scoped>
.stepper { flex-shrink: 0; height: 44px; display: flex; align-items: center; border-radius: 12px; background: var(--c-primary); color: var(--c-on-primary); }
button { width: 40px; height: 44px; padding: 0; border: 0; background: transparent; color: inherit; display: grid; place-items: center; cursor: pointer; }
#app button:focus-visible { outline-color: var(--c-on-primary); outline-offset: -4px; }
b { min-width: 18px; text-align: center; }
</style>
