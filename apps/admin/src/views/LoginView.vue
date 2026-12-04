<script setup>
import { useRouter, useRoute } from 'vue-router'
import { useAuth } from '@/stores/auth'
import LoginPage from '@shared/ui/LoginPage.vue'

const auth = useAuth()
const router = useRouter()
const route = useRoute()

const tagline = 'Set up and run your restaurant'
const points = ['Menu, tables and staff', 'Sales, GST and profit reports', 'Stock, payroll and expenses']
</script>

<template>
  <LoginPage app="Admin" audience="Owner and manager" :tagline="tagline" :points="points" :login="auth.login"
             @success="router.replace(route.query.next || '/')" />
</template>
