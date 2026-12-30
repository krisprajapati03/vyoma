import { defineAuthStore } from '@shared/stores/auth.js'
export const useAuth = defineAuthStore('web') // one app for owner, manager and staff
