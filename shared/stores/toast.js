import { defineStore } from 'pinia'

let n = 0
export const useToast = defineStore('toast', {
  state: () => ({ items: [] }),
  actions: {
    show(text, kind = 'info', ms = 3500) {
      const id = ++n
      this.items.push({ id, text, kind })
      setTimeout(() => { this.items = this.items.filter((t) => t.id !== id) }, ms)
    },
    ok(text) { this.show(text, 'ok') },
    error(text) { this.show(text, 'error', 5000) },
  },
})
