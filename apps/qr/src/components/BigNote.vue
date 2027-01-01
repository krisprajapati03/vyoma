<script setup>
// Large icon, one heading, one sentence: approved, sent, thank you, problems.
defineProps({ icon: { type: [Object, Function], required: true }, title: { type: String, required: true }, text: { type: String, default: '' }, strong: Boolean })
</script>

<template>
  <div class="note">
    <span class="ic" :class="{ strong }"><component :is="icon" :size="44" /></span>
    <h2>{{ title }}</h2>
    <p v-if="text" class="muted">{{ text }}</p>
  </div>
</template>

<style scoped>
.note { display: flex; flex-direction: column; align-items: center; gap: 12px; padding: 24px 8px 6px; text-align: center; }
.ic { width: 92px; height: 92px; border-radius: 31px; display: grid; place-items: center; background: var(--c-tint); color: var(--c-tint-ink); }
.ic.strong { background: var(--c-active); color: var(--c-on-active); }
#app h2 { font-size: 26px; margin-top: 8px; text-wrap: balance; overflow-wrap: anywhere; }
</style>
