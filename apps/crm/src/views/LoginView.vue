<script setup>
import { useRouter } from 'vue-router'
import { useAuth } from '@/stores/auth'
import LoginPage from '@shared/ui/LoginPage.vue'

const auth = useAuth()
const router = useRouter()

const tagline = 'Manage every Vyoma restaurant'
const points = ['Leads, onboarding and plans', 'Subscriptions and invoices', 'Support tickets']
</script>

<template>
  <LoginPage app="CRM" audience="Sales, support and finance team" :tagline="tagline" :points="points" :login="auth.login" forgot="/forgot-password"
             @success="router.replace('/')" />
</template>
