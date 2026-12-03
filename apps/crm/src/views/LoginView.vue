<script setup>
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { useAuth } from '@/stores/auth'

const auth = useAuth()
const router = useRouter()
const email = ref('')
const password = ref('')
const error = ref('')
const busy = ref(false)

async function submit() {
  error.value = ''
  busy.value = true
  try {
    await auth.login(email.value.trim(), password.value)
    router.replace('/')
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="wrap">
    <form class="card box" @submit.prevent="submit">
      <div class="logo">V</div>
      <h1>Vyoma CRM sign in</h1>
      <p class="muted">Sales, support and finance team</p>
      <label class="field"><span class="label">Email</span>
        <input class="input" type="email" v-model="email" autocomplete="username" required autofocus />
      </label>
      <label class="field"><span class="label">Password</span>
        <input class="input" type="password" v-model="password" autocomplete="current-password" required />
      </label>
      <p v-if="error" class="error-text">{{ error }}</p>
      <button class="btn btn-lg btn-block" :disabled="busy">{{ busy ? 'Signing in...' : 'Sign in' }}</button>
    </form>
  </div>
</template>

<style scoped>
.wrap { min-height: 100dvh; display: grid; place-items: center; padding: 20px; }
.box { width: 100%; max-width: 380px; padding: 28px; display: flex; flex-direction: column; gap: 14px; }
.logo {
  width: 52px; height: 44px; border-radius: 10px; display: grid; place-items: center;
  background: var(--c-primary); color: var(--c-on-primary); font-weight: 800; font-size: 13px;
}
</style>
