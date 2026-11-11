import { defineStore } from 'pinia'
import { api } from '@shared/api/client'

// The cashier's cash shift. Payments are refused by the server until a shift is open.
export const useShift = defineStore('shift', {
  state: () => ({ shift: null, loaded: false }),
  getters: { isOpen: (s) => !!s.shift && !s.shift.closed_at },
  actions: {
    async load() {
      const r = await api('/shifts/current')
      this.shift = r.shift
      this.loaded = true
    },
    async open(openingPaise) {
      this.shift = (await api('/shifts/open', { method: 'POST', body: { opening_cash: openingPaise } })).shift
    },
    async close(countedPaise) {
      const r = await api('/shifts/close', { method: 'POST', body: { closing_cash: countedPaise } })
      this.shift = null
      return r.shift // the closed shift with its summary
    },
  },
})
