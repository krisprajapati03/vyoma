<script setup>
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useRoute } from 'vue-router'
import { useAuth } from '@/stores/auth'
import { useCart } from '@/stores/cart'
import { useLive } from '@/stores/live'
import { useShift } from '@/stores/shift'
import HeaderControls from '@shared/ui/HeaderControls.vue'
import NotificationBell from '@/components/NotificationBell.vue'
import QrInbox from '@/components/QrInbox.vue'
import ShiftModal from '@/components/ShiftModal.vue'
import PrintSettings from '@/components/PrintSettings.vue'

const route = useRoute()
const auth = useAuth()
const cart = useCart()
const live = useLive()
const shift = useShift()
const showShift = ref(false)
const showPrint = ref(false)

const titles = { '/pos': 'Vyoma POS', '/waiter': 'Vyoma Waiter', '/kitchen': 'Vyoma Kitchen' }
const hasShift = computed(() => auth.can('shift.manage'))

onMounted(() => {
  live.start()
  if (hasShift.value) shift.load().catch(() => {})
})
onBeforeUnmount(() => live.stop())

function beforeLogout() {
  cart.$reset() // the next person on a shared device starts clean
  live.stop()
}
</script>

<template>
  <div class="shell">
    <header class="top">
      <strong class="brand">{{ titles[route.path] || 'Vyoma POS' }}</strong>
      <button v-if="hasShift" class="btn btn-sm" :class="shift.isOpen ? 'btn-outline' : ''" @click="showShift = true">
        <span class="lbl-long">{{ shift.isOpen ? 'Shift open' : 'Open shift' }}</span><span class="lbl-short">Shift</span>
      </button>
      <span class="spacer" />
      <button class="btn btn-ghost btn-sm" title="Printer settings" aria-label="Printer settings" @click="showPrint = true">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M6 9V3h12v6M6 18H4a1 1 0 0 1-1-1v-6a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v6a1 1 0 0 1-1 1h-2M6 14h12v7H6z" /></svg>
      </button>
      <QrInbox v-if="auth.can('qr.approve')" />
      <NotificationBell />
      <HeaderControls @before-logout="beforeLogout" />
    </header>
    <main class="main"><router-view /></main>
    <ShiftModal v-if="showShift" @close="showShift = false" />
    <PrintSettings v-if="showPrint" @close="showPrint = false" />
  </div>
</template>

<style scoped>
.shell { height: 100dvh; display: flex; flex-direction: column; }
.top {
  display: flex; align-items: center; gap: 8px; padding: 8px 12px; min-height: 52px; flex-wrap: wrap;
  background: var(--c-surface); border-bottom: 1px solid var(--c-border);
}
.brand { font-size: 16px; letter-spacing: .3px; margin-right: 4px; }
.main { flex: 1; min-height: 0; overflow: auto; }
.top > * { flex-shrink: 0; }
.lbl-short { display: none; }
/* Phone: the bar is one fixed-height line that never scrolls; everything is made compact so it fits */
@media (max-width: 600px) {
  .top { flex-wrap: nowrap; gap: 4px; padding: 6px 8px; min-height: 48px; overflow: visible; }
  .brand { font-size: 15px; margin-right: 0; flex-shrink: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .spacer { min-width: 0; }
  .top :deep(.hc) { flex-shrink: 1; min-width: 0; }
  .lbl-long { display: none; }
  .lbl-short { display: inline; }
  .top :deep(.btn-sm) { padding-left: 8px; padding-right: 8px; white-space: nowrap; font-size: 13px; }
  .top :deep(.qr-long) { display: none; }
}
</style>
