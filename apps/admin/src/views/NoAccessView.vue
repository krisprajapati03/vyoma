<script setup>
import { useRouter } from 'vue-router'
import { useAuth } from '@/stores/auth'
const auth = useAuth()
const router = useRouter()
async function out() { await auth.logout(); router.replace('/login') }
</script>

<template>
  <div class="wrap">
    <div class="card box">
      <h2>No panel assigned</h2>
      <p class="muted">Your account is active, but your role has no panel yet. Ask the owner or manager to give your role access.</p>
      <button class="btn btn-secondary" @click="out">Sign out</button>
    </div>
  </div>
</template>

<style scoped>
.wrap { min-height: 100dvh; display: grid; place-items: center; padding: 16px; }
.box { padding: 24px; display: flex; flex-direction: column; gap: 12px; max-width: 380px; }
</style>
