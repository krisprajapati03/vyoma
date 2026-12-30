<script setup>
import { useRouter, useRoute } from 'vue-router'
import { useAuth } from '@/stores/auth'
import LoginPage from '@shared/ui/LoginPage.vue'

const auth = useAuth()
const router = useRouter()
const route = useRoute()

const tagline = 'Run your whole restaurant from one place'
const points = ['GST bills with split payments', 'Table orders sent live to the kitchen', 'Menu, staff, stock and reports']
</script>

<template>
  <LoginPage audience="Owner, manager, cashier, waiter and kitchen" :tagline="tagline" :points="points" :login="auth.login"
             @success="router.replace(route.query.next || '/')" />
</template>
