<script setup>
import { ref } from 'vue'
import { useLive } from '@/stores/live'

const live = useLive()
const open = ref(false)

const ago = (iso) => {
  const m = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 60000))
  return m < 1 ? 'now' : m < 60 ? `${m} min ago` : `${Math.round(m / 60)} h ago`
}
function toggle() {
  open.value = !open.value
  if (open.value) live.loadNotifications()
}
</script>

<template>
  <div class="bell">
    <button class="btn btn-ghost btn-sm" aria-label="Notifications" @click="toggle">
      <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M18 8a6 6 0 0 0-12 0c0 7-3 9-3 9h18s-3-2-3-9" /><path d="M13.7 21a2 2 0 0 1-3.4 0" />
      </svg><span v-if="live.unread" class="count">{{ live.unread > 9 ? '9+' : live.unread }}</span>
    </button>
    <span v-if="!live.connected" class="dot" title="Live updates are reconnecting" />

    <template v-if="open">
      <div class="scrim" @click="open = false" />
      <div class="panel card">
        <div class="row head">
          <strong class="grow">Notifications</strong>
          <button class="btn btn-ghost btn-sm" :disabled="!live.unread" @click="live.markAllRead()">Mark all read</button>
        </div>
        <p v-if="!live.items.length" class="empty">Nothing yet.</p>
        <div v-for="n in live.items" :key="n.id" class="item" :class="{ unread: !n.read }">
          <div class="bold">{{ n.title }}</div>
          <div v-if="n.body" class="small muted">{{ n.body }}</div>
          <div class="small faint">{{ ago(n.created_at) }}</div>
        </div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.bell { position: relative; }
.count {
  position: absolute; top: -2px; right: -2px; min-width: 18px; height: 18px; padding: 0 4px; border-radius: 99px;
  display: grid; place-items: center; font-size: 11px; font-weight: 800; background: var(--c-active); color: var(--c-on-active);
}
.dot { position: absolute; bottom: 2px; right: 2px; width: 8px; height: 8px; border-radius: 50%; border: 2px solid var(--c-text); background: var(--c-surface); }
.scrim { position: fixed; inset: 0; z-index: 70; }
.panel {
  position: fixed; z-index: 71; top: 56px; right: 10px; width: min(360px, calc(100vw - 20px)); max-height: 70dvh; overflow: auto;
  box-shadow: 0 10px 40px var(--c-shadow);
}
.head { padding: 10px 12px; border-bottom: 1px solid var(--c-border); position: sticky; top: 0; background: var(--c-surface); }
.item { padding: 10px 12px; border-bottom: 1px solid var(--c-border); }
.item.unread { background: var(--c-surface-alt); border-left: 3px solid var(--c-primary); }
</style>
