<script setup>
import { useRouter, useRoute } from 'vue-router'
import { useAuth } from '@/stores/auth'
import LoginPage from '@shared/ui/LoginPage.vue'

const auth = useAuth()
const router = useRouter()
const route = useRoute()

const tagline = 'Billing, KOT and kitchen screens for restaurants in India'
const points = ['GST bills with split payments', 'Table orders sent live to the kitchen', 'Works on phone, tablet and PC']
</script>

<template>
  <LoginPage app="POS" audience="Cashier, waiter and kitchen" :tagline="tagline" :points="points" :login="auth.login"
             @success="router.replace(route.query.next || '/')" />
</template>
