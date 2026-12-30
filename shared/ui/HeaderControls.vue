<script setup>
// Right side of every restaurant top bar: outlet picker, theme, sign out.
// Uses the app's own auth store (each app provides src/stores/auth.js).
import { ref } from 'vue'
import { useAuth } from '@/stores/auth'
import { setTheme } from '../theme/palette.js'
import Modal from './Modal.vue'

const emit = defineEmits(['before-logout'])
const auth = useAuth()

function changeOutlet(e) {
  auth.setOutlet(e.target.value)
  location.reload() // reload so every screen shows the new outlet's data
}
const dark = ref(document.documentElement.dataset.theme === 'dark')
function toggleTheme() {
  const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark'
  setTheme(next)
  dark.value = next === 'dark'
}
const confirmOut = ref(false)
async function logout() {
  confirmOut.value = false
  emit('before-logout') // e.g. the POS clears carts so the next person on a shared device starts clean
  await auth.logout()
  // full reload: the next person on a shared device starts with nothing of this session in memory
  location.replace('/login')
}
</script>

<template>
  <div class="hc">
    <select v-if="auth.outlets.length > 1" class="input outlet" :value="auth.outletId" @change="changeOutlet" aria-label="Outlet">
      <option v-for="o in auth.outlets" :key="o.id" :value="o.id">{{ o.name }}</option>
    </select>
    <span v-else-if="auth.outlet" class="muted hide-sm">{{ auth.outlet.name }}</span>

    <slot />

    <button class="btn btn-ghost btn-sm themebtn" @click="toggleTheme" :title="dark ? 'Switch to light' : 'Switch to dark'" aria-label="Toggle light / dark mode">
      <svg v-if="dark" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <circle cx="12" cy="12" r="4" />
        <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
      </svg>
      <svg v-else viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" />
      </svg>
    </button>
    <span class="who hide-sm"><b>{{ auth.me?.name }}</b> <span class="muted">· {{ auth.me?.role }}</span></span>
    <button class="btn btn-secondary btn-sm" @click="confirmOut = true">Sign out</button>

    <Modal v-if="confirmOut" title="Sign out?" @close="confirmOut = false">
      <p>Are you sure you want to sign out?</p>
      <template #footer>
        <button class="btn btn-outline" @click="confirmOut = false">Cancel</button>
        <button class="btn" @click="logout">Sign out</button>
      </template>
    </Modal>
  </div>
</template>

<style scoped>
.hc { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: flex-end; }
/* phone: the bar must never be wider than the screen - the outlet picker is the part that shrinks (and cuts its name) */
@media (max-width: 600px) {
  .hc { flex-wrap: nowrap; gap: 4px; white-space: nowrap; min-width: 0; flex: 0 1 auto; }
  .outlet { flex: 1 1 0; min-width: 56px; max-width: 130px; padding: 2px 4px; font-size: 13px; text-overflow: ellipsis; }
}
.outlet { width: auto; max-width: 200px; min-height: 32px; padding: 4px 8px; font-size: 14px; }
.who { white-space: nowrap; }
.themebtn { width: 34px; min-width: 34px; height: 34px; min-height: 34px; padding: 0; display: inline-flex; align-items: center; justify-content: center; font-size: 17px; line-height: 1; }
</style>
