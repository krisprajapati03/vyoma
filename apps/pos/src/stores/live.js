import { defineStore } from 'pinia'
import { api } from '@shared/api/client'
import { openStream, beep } from '@shared/api/stream'
import { useToast } from '@shared/stores/toast'

// Screens subscribe to live events by type: const off = onLive('table.updated', reload)
const listeners = new Map()
export function onLive(type, cb) {
  if (!listeners.has(type)) listeners.set(type, new Set())
  listeners.get(type).add(cb)
  return () => listeners.get(type)?.delete(cb)
}
const emit = (type, data) => listeners.get(type)?.forEach((cb) => { try { cb(data) } catch { /* ignore */ } })

// notifications that are worth a sound for the person who receives them
const LOUD = new Set(['kot.new', 'kot.ready', 'bill.requested', 'qr.request', 'qr.order', 'qr.payment'])

let stop = null
let wasConnected = false

export const useLive = defineStore('live', {
  state: () => ({ connected: false, items: [] }),
  getters: {
    unread: (s) => s.items.filter((n) => !n.read).length,
  },
  actions: {
    start() {
      if (stop) return
      this.loadNotifications()
      stop = openStream(
        (ev) => {
          if (ev.type === 'notification') {
            this.items.unshift({ ...ev.data, read: false })
            this.items = this.items.slice(0, 50)
            useToast().show(ev.data.title, 'info', 5000)
            if (LOUD.has(ev.data.type)) beep()
          }
          emit(ev.type, ev.data)
        },
        (up) => {
          this.connected = up
          // after a dropped connection, tell every screen to reload so nothing stays stale
          if (up && wasConnected) emit('resync')
          if (up) wasConnected = true
        },
      )
    },
    stop() { stop?.(); stop = null; wasConnected = false; this.connected = false },
    async loadNotifications() {
      try { this.items = await api('/notifications') } catch { /* the bell is optional */ }
    },
    async markAllRead() {
      this.items = this.items.map((n) => ({ ...n, read: true }))
      try { await api('/notifications/read', { method: 'POST', body: { ids: [] } }) } catch { /* ignore */ }
    },
  },
})
