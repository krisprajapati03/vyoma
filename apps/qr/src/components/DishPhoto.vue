<script setup>
// The dish's photo, or a quiet plate icon when the restaurant has not added one.
import { Utensils } from '@lucide/vue'
defineProps({ src: { type: String, default: '' }, size: { type: Number, default: 88 }, round: Boolean })
</script>

<template>
  <span class="ph" :style="{ width: size + 'px', height: size + 'px', borderRadius: round ? '50%' : Math.round(size / 6) + 'px' }" aria-hidden="true">
    <img v-if="src" :src="src" alt="" loading="lazy" /><Utensils v-else :size="Math.round(size / 3.4)" :stroke-width="1.5" />
  </span>
</template>

<style scoped>
.ph { flex-shrink: 0; display: grid; place-items: center; overflow: hidden; background: var(--c-photo); color: var(--c-accent-ink); }
img { width: 100%; height: 100%; object-fit: cover; display: block; }
</style>
