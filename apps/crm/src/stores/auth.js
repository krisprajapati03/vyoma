// CRM staff (your company) sign in here. Completely separate from restaurant users.
import { defineStore } from 'pinia'
import { api, loadSession, saveSession } from '@shared/api/client'

export const useAuth = defineStore('auth', {
  state: () => ({ session: loadSession(), me: null }),
  getters: {
    isLoggedIn: (s) => !!s.session?.access_token,
    role: (s) => s.me?.role || s.session?.user?.role || '',
    perms: (s) => s.me?.perms || [],
    can() { return (perm) => !perm || this.perms.includes(perm) },
  },
  actions: {
    async loadMe() { this.me = await api('/crm/access') }, // role + permissions always come from the server
    async login(email, password) {
      this.session = await api('/crm/auth/login', { method: 'POST', body: { email, password }, auth: false })
      saveSession(this.session)
      await this.loadMe()
    },
    async ensureMe() {
      if (!this.me && this.isLoggedIn) {
        try { await this.loadMe() } catch { this.clear() }
      }
    },
    clear() { this.session = null; this.me = null; saveSession(null) },
    async logout() {
      const rt = this.session?.refresh_token
      this.clear()
      if (rt) api('/auth/logout', { method: 'POST', body: { refresh_token: rt }, auth: false }).catch(() => {})
    },
  },
})
