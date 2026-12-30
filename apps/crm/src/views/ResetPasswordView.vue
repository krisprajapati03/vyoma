<script setup>
import { ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import '../auth-card.css'

const route = useRoute()
const router = useRouter()
const auth = useAuth()

// the token is in the part after "#", which the browser never sends to a server or its logs
const token = new URLSearchParams(route.hash.slice(1)).get('token') || ''
const password = ref('')
const again = ref('')
const busy = ref(false)
const done = ref(false)
const error = ref('')
const ready = computed(() => password.value.length >= 8 && again.value.length > 0 && !busy.value)

async function submit() {
  if (!ready.value) return
  if (password.value !== again.value) { error.value = 'The two passwords are not the same'; return }
  busy.value = true
  error.value = ''
  try {
    await api('/crm/auth/reset-password', { method: 'POST', body: { token, password: password.value }, auth: false })
    auth.clear() // every session of this account was signed out by the server
    done.value = true
  } catch (e) { error.value = e.message } finally { busy.value = false }
}
</script>

<template>
  <div class="authwrap">
    <form class="card pad authbox" @submit.prevent="submit">
      <h1>Choose a new password</h1>
      <template v-if="done">
        <p role="status">Your password is changed.</p>
        <button type="button" class="btn btn-lg btn-block" @click="router.replace('/login')">Sign in</button>
      </template>
      <template v-else-if="!token">
        <p class="error-text">This link is not complete. Ask for a new one.</p>
        <router-link to="/forgot-password">Send a new link</router-link>
      </template>
      <template v-else>
        <label class="field"><span class="label">New password (8 characters or more)</span>
          <input class="input" type="password" v-model="password" autocomplete="new-password" maxlength="72" autofocus required /></label>
        <label class="field"><span class="label">Type it again</span>
          <input class="input" type="password" v-model="again" autocomplete="new-password" maxlength="72" required /></label>
        <p v-if="error" class="error-text" role="alert">{{ error }}</p>
        <button class="btn btn-lg btn-block" :disabled="!ready">{{ busy ? 'Saving' : 'Save password' }}</button>
        <router-link to="/forgot-password">Send a new link</router-link>
      </template>
    </form>
  </div>
</template>
