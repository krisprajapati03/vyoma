<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { useToast } from '@shared/stores/toast'
import { formatINR } from '@shared/api/money'

const auth = useAuth()
const toast = useToast()
const f = ref(null)
const loading = ref(true)
const busy = ref(false)

onMounted(async () => {
  try {
    const o = await api('/outlet')
    f.value = { ...o, gst_percent: o.gst_rate_bp / 100, sc_percent: o.service_charge_bp / 100 }
  } catch (e) { toast.error(e.message) } finally { loading.value = false }
})

const taxModes = [
  { v: 'regular_gst', t: 'Regular GST', d: 'Tax invoice with CGST + SGST on the total bill.' },
  { v: 'composition', t: 'Composition scheme', d: 'Bill of Supply. No GST is charged to the customer.' },
  { v: 'no_tax', t: 'No tax', d: 'Plain bill without any tax lines.' },
]

// Only an illustration. The real calculation always happens on the server.
const example = computed(() => {
  if (!f.value) return null
  const base = 100000 // Rs 1000
  const rate = f.value.tax_mode === 'regular_gst' ? Math.round(Number(f.value.gst_percent) * 100) : 0
  const sc = Math.round(Number(f.value.sc_percent || 0) * 100)
  if (f.value.price_mode === 'inclusive' && rate) {
    const taxable = Math.round(base * 10000 / (10000 + rate))
    return { taxable, tax: base - taxable, total: base }
  }
  const taxable = base + Math.round(base * sc / 10000)
  const tax = Math.round(taxable * rate / 10000)
  return { taxable, tax, total: Math.round((taxable + tax) / 100) * 100 }
})

async function save() {
  busy.value = true
  try {
    const x = f.value
    await api('/outlet', {
      method: 'PUT',
      body: {
        id: x.id, name: x.name, address: x.address, city: x.city, state_code: x.state_code, phone: x.phone,
        gstin: x.gstin, fssai: x.fssai, upi_id: x.upi_id, qr_enabled: x.qr_enabled, qr_auto_accept: x.qr_auto_accept, tax_mode: x.tax_mode, price_mode: x.price_mode,
        gst_rate_bp: Math.round(Number(x.gst_percent) * 100), service_charge_bp: Math.round(Number(x.sc_percent || 0) * 100),
      },
    })
    await auth.loadMe()
    toast.ok('Settings saved')
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>Outlet &amp; GST</h1></div>
    <p v-if="loading" class="empty">Loading...</p>

    <form v-else-if="f" class="stack" @submit.prevent="save">
      <div class="card pad stack">
        <h2>Outlet profile</h2>
        <p class="hint">This is printed at the top of every bill.</p>
        <div class="form-grid">
          <label class="field full"><span class="label">Outlet name</span><input class="input" v-model="f.name" maxlength="120" required /></label>
          <label class="field full"><span class="label">Address</span><input class="input" v-model="f.address" /></label>
          <label class="field"><span class="label">City</span><input class="input" v-model="f.city" /></label>
          <label class="field"><span class="label">Phone</span><input class="input" type="tel" v-model="f.phone" /></label>
          <label class="field"><span class="label">GSTIN</span><input class="input" v-model="f.gstin" maxlength="15" placeholder="27ABCDE1234F1Z5" style="text-transform:uppercase" /></label>
          <label class="field"><span class="label">GST state code</span><input class="input" v-model="f.state_code" maxlength="2" placeholder="27" inputmode="numeric" /></label>
          <label class="field"><span class="label">FSSAI number</span><input class="input" v-model="f.fssai" maxlength="14" inputmode="numeric" placeholder="14 digits" /></label>
        </div>
      </div>

      <div class="card pad stack">
        <h2>Tax on the bill</h2>
        <p class="hint">GST is applied once on the total bill, not on each item.</p>
        <div class="stack">
          <label v-for="m in taxModes" :key="m.v" class="opt" :class="{ on: f.tax_mode === m.v }">
            <input type="radio" name="tm" :value="m.v" v-model="f.tax_mode" />
            <span><b>{{ m.t }}</b><br /><span class="small muted">{{ m.d }}</span></span>
          </label>
        </div>

        <div v-if="f.tax_mode === 'regular_gst'" class="form-grid">
          <label class="field"><span class="label">GST rate (%)</span>
            <select class="input" v-model.number="f.gst_percent">
              <option :value="5">5% (restaurants, no input credit)</option>
              <option :value="18">18% (with input credit)</option>
              <option :value="12">12%</option>
              <option :value="0">0%</option>
            </select>
          </label>
          <div class="field"><span class="label">Menu prices are</span>
            <div class="seg">
              <button type="button" :class="{ on: f.price_mode === 'exclusive' }" @click="f.price_mode = 'exclusive'">Without GST</button>
              <button type="button" :class="{ on: f.price_mode === 'inclusive' }" @click="f.price_mode = 'inclusive'">With GST</button>
            </div>
          </div>
        </div>

        <label class="field" style="max-width:260px"><span class="label">Service charge (%)</span>
          <input class="input" type="number" min="0" max="20" step="0.5" v-model="f.sc_percent" />
          <span class="hint">Keep 0 unless you charge it. Customers may refuse a service charge.</span>
        </label>

        <div v-if="example" class="example">
          <b>Example</b>: a ₹1,000 order → taxable {{ formatINR(example.taxable) }},
          GST {{ formatINR(example.tax) }}, <b>total {{ formatINR(example.total) }}</b>
        </div>
      </div>

      <div class="card pad stack">
        <h2>Payment QR</h2>
        <label class="field"><span class="label">Restaurant UPI ID</span>
          <input class="input" v-model="f.upi_id" placeholder="shopname@bank" autocapitalize="off" />
          <span class="hint">A UPI QR with the bill amount is printed below every bill. Cashiers confirm the payment manually.</span>
        </label>
      </div>

      <div class="card pad stack">
        <h2>Customer QR ordering</h2>
        <label class="row sw"><span class="switch"><input type="checkbox" v-model="f.qr_enabled" /><span /></span><span><b>Let guests order from their phone</b><br /><span class="small muted">Print the table QR codes from the Tables page. A waiter approves each table before guests can order.</span></span></label>
        <label class="row sw" :class="{ dim: !f.qr_enabled }"><span class="switch"><input type="checkbox" v-model="f.qr_auto_accept" :disabled="!f.qr_enabled" /><span /></span><span><b>Send guest orders straight to the kitchen</b><br /><span class="small muted">Off (recommended): staff accept each QR order first. On: no approval step for orders.</span></span></label>
      </div>

      <div class="row" style="justify-content:flex-end"><button class="btn btn-lg" :disabled="busy">Save settings</button></div>
    </form>
  </div>
</template>

<style scoped>
.opt { display: flex; gap: 12px; align-items: flex-start; padding: 12px; border: 1px solid var(--c-border-strong); border-radius: 12px; cursor: pointer; }
.opt.on { border-color: var(--c-primary); background: var(--c-surface-alt); box-shadow: inset 0 0 0 1px var(--c-primary); }
.opt input { width: 18px; height: 18px; margin-top: 2px; accent-color: var(--c-primary); }
.seg { display: grid; grid-template-columns: 1fr 1fr; background: var(--c-secondary); border-radius: 10px; padding: 3px; gap: 3px; }
.seg button { border: 0; background: transparent; padding: 9px; border-radius: 8px; font-weight: 600; cursor: pointer; min-height: 40px; }
.seg button.on { background: var(--c-active); color: var(--c-on-active); }
.sw { align-items: flex-start; gap: 12px; cursor: pointer; }
.dim { opacity: .5; }
.example { padding: 12px; border-radius: 10px; background: var(--c-surface-alt); border: 1px dashed var(--c-border-strong); }
</style>
