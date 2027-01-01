<script setup>
// One sign-in page for every Vyoma app (restaurant app, CRM). An app passes its name, who signs in, a short tagline and points
// that shows what the app produces, and a `login(email, password)` function. Colors come from the palette only.
import { ref, computed } from 'vue'
import { setTheme } from '../theme/palette.js'

const props = defineProps({
  app: { type: String, default: '' },             // "CRM", empty for the restaurant app
  audience: { type: String, default: '' },        // "Cashier, waiter and kitchen"
  tagline: { type: String, default: '' },        // one plain sentence on the brand panel
  points: { type: Array, default: () => [] },     // what this app does, short lines
  login: { type: Function, required: true },      // async (email, password) => void, throws Error(message)
  forgot: { type: String, default: '' },          // route of the "forgot password" page, if the app has one
})
const emit = defineEmits(['success'])

const email = ref('')
const password = ref('')
const show = ref(false)
const error = ref('')
const busy = ref(false)
const dark = ref(document.documentElement.dataset.theme === 'dark')
const canSubmit = computed(() => email.value.trim() && password.value && !busy.value)

async function submit() {
  if (!canSubmit.value) return
  error.value = ''
  busy.value = true
  try {
    await props.login(email.value.trim(), password.value)
    emit('success')
  } catch (e) {
    error.value = e?.message || 'Could not sign in. Try again'
  } finally {
    busy.value = false
  }
}

function toggleTheme() {
  const next = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark'
  setTheme(next)
  dark.value = next === 'dark'
}
</script>

<template>
  <div class="lp">
    <aside class="side" aria-hidden="true">
      <p v-if="tagline" class="tag">{{ tagline }}</p>
      <ul v-if="points.length">
        <li v-for="p in points" :key="p">{{ p }}</li>
      </ul>
    </aside>

    <main class="main">
      <header class="bar">
        <span class="logo"><span class="mark">V</span><span class="word">Vyoma</span></span>
        <button type="button" class="btn btn-ghost btn-sm" @click="toggleTheme"
                :aria-label="dark ? 'Switch to light theme' : 'Switch to dark theme'">{{ dark ? 'Light' : 'Dark' }}</button>
      </header>

      <form class="form" @submit.prevent="submit" novalidate>
        <div class="head">
          <h1>Sign in to Vyoma{{ app ? ' ' + app : '' }}</h1>
          <p class="muted">{{ audience }}</p>
        </div>

        <label class="f">
          <span>Email</span>
          <input class="input" type="email" v-model="email" autocomplete="username" inputmode="email"
                 placeholder="name@restaurant.com" autofocus required />
        </label>

        <label class="f">
          <span>Password</span>
          <div class="pw">
            <input class="input" :type="show ? 'text' : 'password'" v-model="password"
                   autocomplete="current-password" required />
            <button type="button" class="eye" @click="show = !show"
                    :aria-label="show ? 'Hide password' : 'Show password'" :aria-pressed="show">{{ show ? 'Hide' : 'Show' }}</button>
          </div>
        </label>

        <p v-if="error" class="alert" role="alert">{{ error }}</p>

        <button class="btn btn-lg btn-block go" :disabled="!canSubmit">{{ busy ? 'Signing in' : 'Sign in' }}</button>

        <router-link v-if="forgot" class="hint" :to="forgot">Forgot password?</router-link>
        <p v-else class="hint muted">Forgot your password? Ask your owner or Vyoma support to reset it</p>
      </form>

    </main>
  </div>
</template>

<style scoped>
.lp { --ease: cubic-bezier(0.22, 1, 0.36, 1); min-height: 100dvh; display: grid; grid-template-columns: minmax(0, 1fr); background: var(--c-bg); }

/* ---- main column ---- */
.main { display: flex; flex-direction: column; min-height: 100dvh; padding: 16px 24px 24px; }
.bar { display: flex; align-items: center; justify-content: space-between; height: 40px; }
.logo { display: flex; align-items: center; gap: 8px; }
.mark {
  width: 28px; height: 28px; border-radius: 8px; display: grid; place-items: center;
  background: var(--c-primary); color: var(--c-on-primary); font-weight: 500; font-size: 16px;
}
.word { font-size: 18px; line-height: 1; font-weight: 500; }

.form { animation: rise .35s var(--ease) both; width: 100%; max-width: 360px; margin: auto; display: flex; flex-direction: column; gap: 20px; padding: 24px 0; }
.head { display: flex; flex-direction: column; gap: 8px; margin-bottom: 4px; }
h1 { font-size: 28px; line-height: 1.15; font-weight: 500; }
.f { display: flex; flex-direction: column; gap: 8px; font-weight: 500; font-size: 13px; }
.input { min-height: 44px; transition: border-color .15s var(--ease), box-shadow .15s var(--ease); }
.pw { position: relative; }
.pw .input::-ms-reveal, .pw .input::-ms-clear { display: none; } /* Edge draws its own eye, we have Show */
.pw .input { padding-right: 64px; }
.eye {
  position: absolute; right: 4px; top: 4px; height: 36px; padding: 0 12px; border: 0; border-radius: 8px; cursor: pointer;
  background: transparent; color: var(--c-text-muted); font-size: 13px; font-weight: 500;
  transition: background-color .15s var(--ease), color .15s var(--ease);
}
.eye:hover { background: var(--c-hover); color: var(--c-text); }
.eye:focus-visible { outline: 2px solid var(--c-primary); outline-offset: 0; }
.alert {
  border: 1px solid var(--c-border-strong); background: var(--c-surface-alt); border-radius: 10px;
  padding: 12px; font-size: 13px; font-weight: 500;
}
.go { min-height: 48px; border-radius: 10px; font-weight: 500; transition: background-color .15s var(--ease), transform .12s var(--ease); }
.go:active:not(:disabled) { transform: scale(.98); }
.hint { font-size: 13px; }

/* ---- brand panel (wide screens only) ---- */
.side { display: none; }
@keyframes rise { from { opacity: 0; transform: translateY(8px); } to { opacity: 1; transform: none; } }
@media (prefers-reduced-motion: reduce) { .form { animation: none; } .go, .input, .eye { transition: none; } }

@media (min-width: 900px) {
  .lp { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
  .lp > .side + .main { order: -1; }                 /* form left, brand panel right */
  .main { padding: 24px 48px 32px; }
  .side {
    display: flex; flex-direction: column; justify-content: center; gap: 16px; padding: 64px;
    background: var(--c-primary); color: var(--c-on-primary); position: relative;
  }
  .tag { font-size: 40px; line-height: 1.1; font-weight: 500; letter-spacing: -.02em; max-width: 480px; }
  .side ul { list-style: none; margin: 24px 0 0; padding: 0; display: flex; flex-direction: column; gap: 12px; max-width: 420px; }
  .side li { padding-left: 20px; position: relative; opacity: .85; font-size: 15px; }
  .side li::before { content: ''; position: absolute; left: 0; top: .6em; width: 8px; border-top: 1.5px solid var(--c-on-primary); }
}
</style>
