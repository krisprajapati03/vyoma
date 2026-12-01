import { defineStore } from 'pinia'

// One cart (items not yet sent to the kitchen) per table, Takeaway or Delivery, so a waiter can switch
// tables without losing anything. Prices shown here are only a guide: the server prices every KOT itself.
const empty = (label, type, tableId) => ({ label, type, tableId, orderId: null, lines: [] })

export const useCart = defineStore('cart', {
  state: () => ({ carts: {}, activeKey: null }),
  getters: {
    cart: (s) => (s.activeKey ? s.carts[s.activeKey] : null),
    count() { return this.cart ? this.cart.lines.reduce((n, l) => n + l.qty, 0) : 0 },
    isEmpty() { return !this.cart || this.cart.lines.length === 0 },
    guide() { return this.cart ? this.cart.lines.reduce((n, l) => n + l.price * l.qty, 0) : 0 },
    pendingKeys: (s) => Object.keys(s.carts).filter((k) => s.carts[k].lines.length > 0),
  },
  actions: {
    // Step 1 of every order: choose the table (or Takeaway / Delivery).
    select({ type, tableId = null, orderId = null, label }) {
      const key = tableId ? `table:${tableId}` : orderId ? `order:${orderId}` : `new:${type}`
      if (!this.carts[key]) this.carts[key] = empty(label, type, tableId)
      this.carts[key].orderId = orderId
      this.carts[key].label = label
      this.activeKey = key
    },
    leave() { this.activeKey = null },
    // opts (from the size / add-on picker): { variantId, variantName, modifierIds, modifiers: [{name, price}], price }
    // where price is ONE piece including size and add-ons. The same item with another size or add-ons is another line.
    add(item, opts = {}) {
      const c = this.cart
      if (!c) return
      const variantId = opts.variantId || ''
      const mods = [...(opts.modifierIds || [])].sort().join(',')
      const found = c.lines.find((l) => l.itemId === item.id && !l.note && (l.variantId || '') === variantId && [...(l.modifierIds || [])].sort().join(',') === mods)
      if (found) found.qty = Math.min(found.qty + 1, 99)
      else {
        c.lines.push({
          itemId: item.id, name: item.name, price: opts.price ?? item.price, qty: 1, note: '',
          variantId, variantName: opts.variantName || '', modifierIds: opts.modifierIds || [], mods: opts.modifiers || [],
        })
      }
    },
    // items sold by weight: a NEW line each time (100 g and 500 g of the same peda are two lines)
    addWeighed(item, { weightG = 0, amount = 0 }) {
      const c = this.cart
      if (!c) return
      const price = weightG ? Math.round((item.price * weightG) / 1000) : amount
      c.lines.push({ itemId: item.id, name: item.name, price, qty: 1, note: '', ratePerKg: item.price, weightG: weightG || null, amountReq: amount || null })
    },
    remove(i) { this.cart?.lines.splice(i, 1) },
    inc(i) { const l = this.cart?.lines[i]; if (l && l.qty < 99) l.qty++ },
    dec(i) {
      const c = this.cart
      if (!c?.lines[i]) return
      if (c.lines[i].qty > 1) c.lines[i].qty--
      else c.lines.splice(i, 1)
    },
    setNote(i, note) { const l = this.cart?.lines[i]; if (l) l.note = note.slice(0, 120) },
    clear() { if (this.cart) this.cart.lines = [] },
    // after a successful KOT the cart of that table is emptied; a finished takeaway cart is dropped
    sent() {
      const c = this.cart
      if (!c) return
      c.lines = []
      if (!c.tableId && this.activeKey?.startsWith('new:')) delete this.carts[this.activeKey]
    },
  },
})
