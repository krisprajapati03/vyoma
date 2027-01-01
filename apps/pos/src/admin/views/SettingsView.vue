<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { useToast } from '@shared/stores/toast'
import { formatINR } from '@shared/api/money'
import { qrAccents, accentVars } from '@shared/theme/palette.js'
import GatewayCard from '@/admin/components/GatewayCard.vue'

const auth = useAuth()
const toast = useToast()
const f = ref(null)
const loading = ref(true)
const busy = ref(false)

onMounted(async () => {
  try {
    const o = await api('/outlet')
    f.value = { ...o, gst_percent: o.gst_rate_bp / 100, sc_percent: o.service_charge_bp / 100, cashier_disc_percent: o.cashier_max_discount_bp / 100, manager_disc_percent: o.manager_max_discount_bp / 100 }
  } catch (e) { toast.error(e.message) } finally { loading.value = false }
})

const taxModes = [
  { v: 'regular_gst', t: 'Regular GST', d: 'Tax invoice with CGST + SGST on the total bill.' },
  { v: 'composition', t: 'Composition scheme', d: 'Bill of Supply. No GST is charged to the customer.' },
  { v: 'no_tax', t: 'No tax', d: 'Plain bill without any tax lines.' },
]

// the QR menu preview uses the same colour rules as the guest's phone
const look = computed(() => accentVars(f.value?.qr_accent || qrAccents[0].hex))
const accentName = computed(() => qrAccents.find((c) => c.hex === f.value?.qr_accent)?.name || 'Your own colour')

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

// ---- network lock: staff can use the POS only from the restaurant's own internet connection ----
const net = ref(null)
const newIp = ref('')
const newLabel = ref('')
const netBusy = ref(false)

async function loadNet() {
  try { net.value = await api('/outlet/network') } catch (e) { toast.error(e.message) }
}
onMounted(loadNet)

async function addIp(ip, label) {
  netBusy.value = true
  try {
    await api('/outlet/network/rules', { method: 'POST', body: { ip, label } })
    newIp.value = ''; newLabel.value = ''
    await loadNet()
    toast.ok('IP address added')
  } catch (e) { toast.error(e.message) } finally { netBusy.value = false }
}
async function removeIp(r) {
  if (!confirm(`Remove ${r.cidr}?`)) return
  netBusy.value = true
  try { await api(`/outlet/network/rules/${r.id}`, { method: 'DELETE' }); await loadNet() }
  catch (e) { toast.error(e.message) } finally { netBusy.value = false }
}
async function setLock(on) {
  netBusy.value = true
  try {
    await api('/outlet/network/lock', { method: 'PUT', body: { enabled: on } })
    await loadNet()
    toast.ok(on ? 'Network lock is ON' : 'Network lock is OFF')
  } catch (e) { toast.error(e.message); await loadNet() } finally { netBusy.value = false }
}
const myIpListed = computed(() => net.value?.rules.some((r) => r.cidr === net.value.my_ip))

async function save() {
  busy.value = true
  try {
    const x = f.value
    await api('/outlet', {
      method: 'PUT',
      body: {
        id: x.id, name: x.name, address: x.address, city: x.city, state_code: x.state_code, phone: x.phone,
        gstin: x.gstin, fssai: x.fssai, upi_id: x.upi_id, qr_enabled: x.qr_enabled, qr_auto_accept: x.qr_auto_accept, qr_accent: x.qr_accent, qr_pay_first: x.qr_pay_first, takeaway_direct: !!x.takeaway_direct, tax_mode: x.tax_mode, price_mode: x.price_mode,
        gst_rate_bp: Math.round(Number(x.gst_percent) * 100), service_charge_bp: Math.round(Number(x.sc_percent || 0) * 100),
        cashier_max_discount_bp: Math.round(Number(x.cashier_disc_percent) * 100), manager_max_discount_bp: Math.round(Number(x.manager_disc_percent) * 100),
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
        <h2>Takeaway orders</h2>
        <p class="hint">Choose how the cashier handles a takeaway order.</p>
        <div class="stack">
          <label class="opt" :class="{ on: !f.takeaway_direct }">
            <input type="radio" name="tkw" :value="false" v-model="f.takeaway_direct" />
            <span><b>KOT first, then bill</b><br /><span class="small muted">The order goes to the kitchen as a KOT. The cashier bills it after that.</span></span>
          </label>
          <label class="opt" :class="{ on: f.takeaway_direct }">
            <input type="radio" name="tkw" :value="true" v-model="f.takeaway_direct" />
            <span><b>Direct billing</b><br /><span class="small muted">No KOT and nothing goes to the kitchen. The cashier taps Bill &amp; pay and takes the payment straight away.</span></span>
          </label>
        </div>
        <p class="hint">Applies to Takeaway only. Dine-in and Delivery are not changed.</p>
      </div>

      <div v-if="auth.can('discount.apply')" class="card pad stack">
        <h2>Discount limit</h2>
        <p class="hint">The most discount (as a share of the bill) each role can give. Above this, only a higher role can. The owner is never limited. 100 means no limit.</p>
        <div class="form-grid">
          <label class="field"><span class="label">Cashier can give up to (%)</span>
            <input class="input" type="number" min="0" max="100" step="0.5" inputmode="decimal" v-model="f.cashier_disc_percent" required />
          </label>
          <label class="field"><span class="label">Manager can give up to (%)</span>
            <input class="input" type="number" min="0" max="100" step="0.5" inputmode="decimal" v-model="f.manager_disc_percent" required />
          </label>
        </div>
        <p class="hint">Applies to a % or flat discount on the bill. It is checked on the server, so it cannot be bypassed from the screen.</p>
      </div>

      <div class="card pad stack">
        <h2>QR menu colour</h2>
        <p class="hint">Pick your restaurant's colour. Guests see it on the QR menu within a minute of saving, also on phones that are already open.</p>
        <div class="look">
          <div class="stack">
            <div class="swatches" role="radiogroup" aria-label="QR menu colour">
              <button v-for="c in qrAccents" :key="c.hex" type="button" role="radio" class="swatch" :aria-checked="f.qr_accent === c.hex" :aria-label="c.name" :title="c.name" :style="{ '--sw': c.hex }" @click="f.qr_accent = c.hex" />
            </div>
            <label class="row own"><input type="color" v-model="f.qr_accent" aria-label="Pick your own colour" /><span><b>{{ accentName }}</b><br /><span class="small muted">{{ f.qr_accent }}. Tap the box to pick any colour</span></span></label>
          </div>
          <div class="phone" :style="look" aria-hidden="true">
            <div class="ph-top"><b>{{ f.name }}</b><span>Table 1</span></div>
            <div class="ph-body">
              <div class="ph-rail"><span class="on"><i />Starters</span><span><i />Mains</span><span><i />Drinks</span></div>
              <div class="ph-list"><div v-for="d in ['Paneer tikka', 'Veg momos']" :key="d"><i /><p><b>{{ d }}</b>₹180</p><em>+</em></div><strong>View order · 2<span>₹360</span></strong></div>
            </div>
          </div>
        </div>
      </div>

      <div class="card pad stack">
        <h2>Customer QR ordering</h2>
        <label class="row sw"><span class="switch"><input type="checkbox" v-model="f.qr_enabled" /><span /></span><span><b>Let guests order from their phone</b><br /><span class="small muted">Print the table QR codes from the Tables page.</span></span></label>
        <label class="row sw" :class="{ dim: !f.qr_enabled }"><span class="switch"><input type="checkbox" v-model="f.qr_pay_first" :disabled="!f.qr_enabled" /><span /></span><span><b>Guests pay before cooking starts</b><br /><span class="small muted">On: the order goes to the kitchen and the manager only after the payment is confirmed. Off: a waiter approves each table, and guests pay at the end.</span></span></label>
        <label v-if="!f.qr_pay_first" class="row sw" :class="{ dim: !f.qr_enabled }"><span class="switch"><input type="checkbox" v-model="f.qr_auto_accept" :disabled="!f.qr_enabled" /><span /></span><span><b>Send guest orders straight to the kitchen</b><br /><span class="small muted">Off (recommended): staff accept each QR order first. On: no approval step for orders.</span></span></label>
      </div>

      <div class="row" style="justify-content:flex-end"><button class="btn btn-lg" :disabled="busy">Save settings</button></div>
    </form>

    <GatewayCard v-if="f" style="margin-top:16px" />

    <div v-if="net" class="card pad stack" style="margin-top:16px">
      <h2>Network lock</h2>
      <p class="hint">
        When ON, cashiers, waiters and kitchen can sign in and work only from the IP addresses below
        (your restaurant's internet connection). Owner and manager are never blocked.
      </p>

      <label class="row sw">
        <span class="switch"><input type="checkbox" :checked="net.ip_lock" :disabled="netBusy" @change="setLock($event.target.checked)" /><span /></span>
        <span><b>Allow staff only from these IP addresses</b><br />
          <span class="small muted">Add at least one address before turning this on.</span></span>
      </label>

      <div v-if="net.my_ip_ok === false" class="example warn">
        <b>The lock cannot work yet.</b> The server sees <b>{{ net.my_ip }}</b>, which is its own hosting address and not your
        internet connection. Do not add it. Ask your developer to fix the server's IP settings (CLIENT_IP_HEADER / CLIENT_IP_SKIP).
      </div>

      <div class="example">
        This device is connecting from <b>{{ net.my_ip }}</b>.
        <span class="muted small">Open this page while connected to the restaurant's WiFi, then tap the button.</span>
        <div style="margin-top:8px">
          <button type="button" class="btn" :disabled="netBusy || myIpListed || net.my_ip_ok === false" @click="addIp(net.my_ip, 'Restaurant WiFi')">
            {{ myIpListed ? 'Already added' : 'Add this IP as restaurant WiFi' }}
          </button>
        </div>
      </div>

      <details v-if="net.seen" class="small muted">
        <summary>What the server sees (for support)</summary>
        <div>Detected address: <b>{{ net.my_ip }}</b></div>
        <div>X-Forwarded-For: {{ net.seen.x_forwarded_for || '(empty)' }}</div>
        <div>X-Real-IP: {{ net.seen.x_real_ip || '(empty)' }}</div>
      </details>

      <p v-if="!net.rules.length" class="empty">No IP addresses added yet.</p>
      <div v-for="r in net.rules" :key="r.id" class="row" style="justify-content:space-between;gap:8px">
        <span><b>{{ r.cidr }}</b> <span class="muted small">{{ r.label }}</span></span>
        <button type="button" class="btn btn-ghost" :disabled="netBusy" @click="removeIp(r)">Remove</button>
      </div>

      <form class="form-grid" @submit.prevent="addIp(newIp, newLabel)">
        <label class="field"><span class="label">IP address (or range)</span>
          <input class="input" v-model="newIp" placeholder="103.21.5.10 or 103.21.5.0/24" autocapitalize="off" required />
        </label>
        <label class="field"><span class="label">Name (optional)</span>
          <input class="input" v-model="newLabel" maxlength="80" placeholder="Main WiFi" />
        </label>
        <div class="field full"><button class="btn" :disabled="netBusy">Add address</button></div>
      </form>

      <p class="hint">
        Most home and shop internet plans change their public IP now and then. If staff suddenly cannot sign in,
        open this page from the restaurant WiFi and add the new address, or ask your internet provider for a fixed IP.
      </p>
    </div>
  </div>
</template>

<style scoped>
.look { display: flex; flex-wrap: wrap; gap: 24px; align-items: flex-start; justify-content: space-between; }
.look > .stack { flex: 1 1 260px; }
.swatches { display: flex; flex-wrap: wrap; gap: 10px; }
.swatch { width: 44px; height: 44px; border-radius: 50%; border: 1px solid var(--c-border-strong); background: var(--sw); cursor: pointer; }
.swatch[aria-checked="true"] { box-shadow: 0 0 0 3px var(--c-surface), 0 0 0 5px var(--c-text); }
.own { gap: 12px; cursor: pointer; }
.own input { width: 52px; height: 44px; padding: 2px; border: 1px solid var(--c-border-strong); border-radius: 10px; background: var(--c-surface); cursor: pointer; }
.phone { flex: 0 0 236px; border: 1px solid var(--c-border-strong); border-radius: 22px; overflow: hidden; background: var(--c-paper); color: var(--c-paper-ink); font-size: 11px; }
.ph-top { padding: 12px 14px 10px; border-bottom: 1px solid var(--c-border); }
.ph-top b { display: block; font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.ph-body { display: flex; min-height: 176px; }
.ph-rail { width: 62px; background: color-mix(in srgb, var(--c-primary) 6%, var(--c-paper)); }
.ph-rail span { display: grid; justify-items: center; gap: 3px; padding: 7px 0; border-left: 3px solid transparent; }
.ph-rail i { width: 28px; height: 28px; border-radius: 50%; background: color-mix(in srgb, var(--c-primary) 28%, var(--c-paper)); }
.ph-rail .on { background: var(--c-paper); border-color: var(--c-primary); color: var(--c-accent-ink); font-weight: 700; }
.ph-list { flex: 1; padding: 4px 10px 10px; display: flex; flex-direction: column; }
.ph-list div { display: flex; align-items: center; gap: 8px; padding: 9px 0; }
.ph-list i { width: 34px; height: 34px; border-radius: 9px; background: color-mix(in srgb, var(--c-primary) 18%, var(--c-paper)); }
.ph-list p { flex: 1; line-height: 1.4; } .ph-list p b { display: block; }
.ph-list em { width: 24px; height: 24px; border-radius: 8px; display: grid; place-items: center; font-style: normal; font-size: 15px; background: var(--c-primary); color: var(--c-on-primary); }
.ph-list strong { margin-top: auto; padding: 9px 11px; border-radius: 9px; display: flex; justify-content: space-between; background: var(--c-primary); color: var(--c-on-primary); }
.opt { display: flex; gap: 12px; align-items: flex-start; padding: 12px; border: 1px solid var(--c-border-strong); border-radius: 12px; cursor: pointer; }
.opt.on { border-color: var(--c-primary); background: var(--c-surface-alt); box-shadow: inset 0 0 0 1px var(--c-primary); }
.opt input { width: 18px; height: 18px; margin-top: 2px; accent-color: var(--c-primary); }
.seg { display: grid; grid-template-columns: 1fr 1fr; background: var(--c-secondary); border-radius: 10px; padding: 3px; gap: 3px; }
.seg button { border: 0; background: transparent; padding: 9px; border-radius: 8px; font-weight: 600; cursor: pointer; min-height: 40px; }
.seg button.on { background: var(--c-active); color: var(--c-on-active); }
.sw { align-items: flex-start; gap: 12px; cursor: pointer; }
.dim { opacity: .5; }
.warn { border-style: solid; border-color: var(--c-text); }
.example { padding: 12px; border-radius: 10px; background: var(--c-surface-alt); border: 1px dashed var(--c-border-strong); }
</style>
