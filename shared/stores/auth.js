// Auth store for the restaurant apps (Admin and POS). Each app calls defineAuthStore('admin' | 'pos')
// in its own src/stores/auth.js. The server only lets a user into the app their role belongs to.
import { defineStore } from 'pinia'
import { api, loadSession, saveSession, getOutletId, saveOutletId } from '../api/client.js'

export function defineAuthStore(app) {
  return defineStore('auth', {
    state: () => ({
      session: loadSession(),
      me: null,                 // fresh from /api/me: name, role, perms, outlets
      outletId: getOutletId(),
    }),
    getters: {
      isLoggedIn: (s) => !!s.session?.access_token,
      perms: (s) => s.me?.perms || [],
      outlets: (s) => s.me?.outlets || [],
      outlet: (s) => (s.me?.outlets || []).find((o) => o.id === s.outletId) || null,
      can() { return (perm) => this.perms.includes(perm) },
    },
    actions: {
      async login(email, password) {
        this.session = await api('/auth/login', { method: 'POST', body: { email, password, app }, auth: false })
        saveSession(this.session)
        await this.loadMe()
      },
      // Permissions always come from the server, never from what the browser remembers.
      async loadMe() {
        this.me = await api('/me')
        const ok = this.me.outlets.some((o) => o.id === this.outletId)
        if (!ok) this.setOutlet(this.me.outlets[0]?.id || null)
      },
      async ensureMe() {
        if (!this.me && this.isLoggedIn) {
          try { await this.loadMe() } catch { this.clear() }
        }
      },
      setOutlet(id) { this.outletId = id; saveOutletId(id) },
      clear() { this.session = null; this.me = null; saveSession(null) },
      async logout() {
        const rt = this.session?.refresh_token
        this.clear()
        if (rt) api('/auth/logout', { method: 'POST', body: { refresh_token: rt }, auth: false }).catch(() => {})
      },
    },
  })
}
