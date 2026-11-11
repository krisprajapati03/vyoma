<script setup>
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { useAuth } from '@/stores/auth'
import Toasts from '@shared/ui/Toasts.vue'

const auth = useAuth()
const router = useRouter()
const online = ref(navigator.onLine)

const setOnline = () => { online.value = navigator.onLine }

// Re-read permissions from the server regularly and when the app is opened again,
// so a role change or a disabled account takes effect without a manual refresh.
async function syncMe() {
  if (!auth.isLoggedIn || !navigator.onLine) return
  try {
    await auth.loadMe()
    const cur = router.currentRoute.value
    if (cur.matched.some((r) => r.meta.perm && !auth.can(r.meta.perm))) router.replace('/')
  } catch (e) {
    if (e.status === 401 || e.status === 403) { auth.clear(); router.replace('/login') }
  }
}
const onVisible = () => { if (document.visibilityState === 'visible') syncMe() }

let timer
onMounted(() => {
  window.addEventListener('online', setOnline)
  window.addEventListener('offline', setOnline)
  document.addEventListener('visibilitychange', onVisible)
  timer = setInterval(syncMe, 60_000)
})
onBeforeUnmount(() => {
  window.removeEventListener('online', setOnline)
  window.removeEventListener('offline', setOnline)
  document.removeEventListener('visibilitychange', onVisible)
  clearInterval(timer)
})
</script>

<template>
  <div v-if="!online" class="offline">You are offline. Changes cannot be saved until the internet is back.</div>
  <router-view />
  <Toasts />
</template>

<style>
.offline {
  position: sticky; top: 0; z-index: 90; text-align: center; padding: 8px 12px; font-weight: 600;
  background: var(--c-primary); color: var(--c-on-primary);
}
</style>
