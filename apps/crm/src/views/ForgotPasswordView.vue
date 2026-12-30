<script setup>
import { ref } from 'vue'
import { api } from '@shared/api/client'
import '../auth-card.css'

const email = ref('')
const busy = ref(false)
const sent = ref('')
const error = ref('')

async function submit() {
  if (busy.value || !email.value.trim()) return
  busy.value = true
  error.value = ''
  try {
    const r = await api('/crm/auth/forgot-password', { method: 'POST', body: { email: email.value.trim() }, auth: false })
    sent.value = r.message
  } catch (e) { error.value = e.message } finally { busy.value = false }
}
</script>

<template>
  <div class="authwrap">
    <form class="card pad authbox" @submit.prevent="submit">
      <h1>Forgot password</h1>
      <template v-if="sent">
        <p role="status">{{ sent }}</p>
        <p class="muted">The link works once, for 30 minutes. Check the spam folder too.</p>
      </template>
      <template v-else>
        <p class="muted">Enter your CRM email. We will send a link to choose a new password.</p>
        <label class="field"><span class="label">Email</span>
          <input class="input" type="email" v-model="email" autocomplete="username" autofocus required /></label>
        <p v-if="error" class="error-text" role="alert">{{ error }}</p>
        <button class="btn btn-lg btn-block" :disabled="busy || !email.trim()">{{ busy ? 'Sending' : 'Send reset link' }}</button>
      </template>
      <router-link to="/login">Back to sign in</router-link>
    </form>
  </div>
</template>
