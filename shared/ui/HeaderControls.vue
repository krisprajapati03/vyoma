<script setup>
// Right side of every restaurant top bar: outlet picker, theme, sign out.
// Uses the app's own auth store (each app provides src/stores/auth.js).
import { useRouter } from 'vue-router'
import { useAuth } from '@/stores/auth'
import { setTheme } from '../theme/palette.js'

const emit = defineEmits(['before-logout'])
const auth = useAuth()
const router = useRouter()

function changeOutlet(e) {
  auth.setOutlet(e.target.value)
  router.go(0) // reload so every screen shows the new outlet's data
}
function toggleTheme() {
  setTheme(document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark')
}
async function logout() {
  emit('before-logout') // e.g. the POS clears carts so the next person on a shared device starts clean
  await auth.logout()
  router.replace('/login')
}
</script>

<template>
  <div class="hc">
    <select v-if="auth.outlets.length > 1" class="input outlet" :value="auth.outletId" @change="changeOutlet" aria-label="Outlet">
      <option v-for="o in auth.outlets" :key="o.id" :value="o.id">{{ o.name }}</option>
    </select>
    <span v-else-if="auth.outlet" class="muted hide-sm">{{ auth.outlet.name }}</span>

    <slot />

    <button class="btn btn-ghost btn-sm" @click="toggleTheme" title="Light / dark">◐</button>
    <span class="who hide-sm"><b>{{ auth.me?.name }}</b> <span class="muted">· {{ auth.me?.role }}</span></span>
    <button class="btn btn-secondary btn-sm" @click="logout">Sign out</button>
  </div>
</template>

<style scoped>
.hc { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: flex-end; }
.outlet { width: auto; max-width: 200px; min-height: 32px; padding: 4px 8px; font-size: 14px; }
.who { white-space: nowrap; }
</style>
