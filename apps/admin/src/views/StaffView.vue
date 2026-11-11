<script setup>
import { ref, computed, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useAuth } from '@/stores/auth'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'

const auth = useAuth()
const toast = useToast()
const users = ref([])
const roles = ref([])
const loading = ref(true)
const form = ref(null)
const busy = ref(false)

const isOwner = computed(() => auth.me?.role === 'owner')
// a manager can only edit cashier / waiter / kitchen (and themselves); the owner can edit anyone
const canEdit = (u) => isOwner.value || u.id === auth.me?.id || ['cashier', 'waiter', 'kitchen'].includes(u.role_code)
const outletName = (id) => auth.outlets.find((o) => o.id === id)?.name || ''

async function load() {
  loading.value = true
  try { ;[users.value, roles.value] = await Promise.all([api('/users'), api('/roles')]) }
  catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(load)

// roles are fixed for every restaurant; the server says which ones you may give
const assignable = computed(() => roles.value.filter((r) => r.assignable))

function openNew() {
  form.value = {
    name: '', phone: '', email: '', password: '', pin: '', role_id: assignable.value[0]?.id || '',
    outlet_ids: auth.outlets.length === 1 ? [auth.outlets[0].id] : [auth.outletId].filter(Boolean), is_active: true,
  }
}
function openEdit(u) {
  form.value = {
    id: u.id, name: u.name, phone: u.phone, email: u.email, password: '', pin: '', role_id: u.role_id,
    outlet_ids: [...u.outlet_ids], is_active: u.is_active, _roleLocked: u.role_code === 'owner' || u.id === auth.me?.id,
    _self: u.id === auth.me?.id, _hasPin: u.has_pin, _hasPassword: u.has_password,
  }
}
const toggleOutlet = (id) => {
  const a = form.value.outlet_ids
  const i = a.indexOf(id)
  i < 0 ? a.push(id) : a.splice(i, 1)
}

async function save() {
  const f = form.value
  busy.value = true
  try {
    const body = {
      name: f.name, phone: f.phone, email: f.email, password: f.password, pin: f.pin,
      role_id: f.role_id, outlet_ids: f.outlet_ids, is_active: f.is_active,
    }
    await api(f.id ? `/users/${f.id}` : '/users', { method: f.id ? 'PUT' : 'POST', body })
    toast.ok('Saved')
    form.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Staff</h1>
      <button class="btn" :disabled="!assignable.length" @click="openNew">+ Add staff</button>
    </div>

    <div class="card">
      <p v-if="loading" class="empty">Loading...</p>
      <div v-else class="list">
        <div v-for="u in users" :key="u.id" class="list-row" :class="{ off: !u.is_active }">
          <div class="grow">
            <div class="title">{{ u.name }} <span v-if="u.id === auth.me?.id" class="muted small">(you)</span></div>
            <div class="small muted">
              {{ u.email || u.phone || 'PIN login' }}
              <span v-if="u.outlet_ids.length"> · {{ u.outlet_ids.map(outletName).filter(Boolean).join(', ') }}</span>
            </div>
          </div>
          <span class="badge" :class="{ solid: u.role_code === 'owner' }">{{ u.role_name }}</span>
          <span class="small muted hide-sm">
            {{ [u.has_password && 'password', u.has_pin && 'PIN'].filter(Boolean).join(' + ') }}
          </span>
          <span v-if="!u.is_active" class="badge off">Disabled</span>
          <div class="actions">
            <button class="btn btn-outline btn-sm" :disabled="!canEdit(u)" @click="openEdit(u)">Edit</button>
          </div>
        </div>
      </div>
    </div>

    <Modal v-if="form" :title="form.id ? 'Edit staff' : 'Add staff'" wide @close="form = null">
      <form class="form-grid" id="staffform" @submit.prevent="save">
        <label class="field"><span class="label">Full name</span><input class="input" v-model="form.name" maxlength="80" required autofocus /></label>
        <label class="field"><span class="label">Phone</span><input class="input" type="tel" v-model="form.phone" inputmode="tel" /></label>

        <label class="field full"><span class="label">Role</span>
          <select class="input" v-model="form.role_id" :disabled="form._roleLocked" required>
            <option v-if="form._roleLocked" :value="form.role_id">{{ roles.find((r) => r.id === form.role_id)?.name }}</option>
            <option v-for="r in assignable" :key="r.id" :value="r.id">{{ r.name }} → opens {{ r.panel }}</option>
          </select>
          <span v-if="form._roleLocked" class="hint">This role cannot be changed here.</span>
          <span v-else class="hint">The role decides which app and screen this person sees. Roles are the same for every restaurant.</span>
        </label>

        <div class="field full"><span class="label">Works at</span>
          <div class="row wrap">
            <label v-for="o in auth.outlets" :key="o.id" class="check"><input type="checkbox" :checked="form.outlet_ids.includes(o.id)" @change="toggleOutlet(o.id)" />{{ o.name }}</label>
          </div>
        </div>

        <label class="field"><span class="label">Email (for password login)</span><input class="input" type="email" v-model="form.email" autocomplete="off" /></label>
        <label class="field"><span class="label">Password {{ form.id && form._hasPassword ? '(leave empty to keep)' : '' }}</span>
          <input class="input" type="password" v-model="form.password" autocomplete="new-password" placeholder="At least 8 characters" />
        </label>
        <label class="field"><span class="label">PIN {{ form.id && form._hasPin ? '(leave empty to keep)' : '' }}</span>
          <input class="input" inputmode="numeric" pattern="[0-9]*" maxlength="6" v-model="form.pin" autocomplete="off" placeholder="4 to 6 digits" />
          <span class="hint">Quick sign-in on a shared tablet.</span>
        </label>
        <label v-if="form.id && !form._self" class="check"><input type="checkbox" v-model="form.is_active" /><span>Account is active</span></label>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="form = null">Cancel</button>
        <button class="btn" form="staffform" :disabled="busy">Save</button>
      </template>
    </Modal>
  </div>
</template>

<style scoped>
.off { opacity: .6; }
</style>
