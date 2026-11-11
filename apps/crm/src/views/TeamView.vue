<script setup>
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'
import { ROLES, roleLabel, copyText } from '@/lib/format'

const auth = useAuth()
const toast = useToast()

const users = ref([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)

async function load() {
  error.value = ''
  try { users.value = await api('/crm/team') } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

const form = ref(null)
const openNew = () => { form.value = { name: '', email: '', role: 'sales', is_active: true } }
const openEdit = (u) => { form.value = { id: u.id, name: u.name, email: u.email, role: u.role, is_active: u.is_active, self: u.id === auth.me?.id } }
const secret = ref(null)

async function save() {
  const f = form.value
  busy.value = true
  try {
    if (f.id) {
      await api(`/crm/team/${f.id}`, { method: 'PUT', body: { name: f.name, email: f.email, role: f.role, is_active: f.is_active } })
      toast.ok('Saved')
    } else {
      const res = await api('/crm/team', { method: 'POST', body: { name: f.name, email: f.email, role: f.role } })
      secret.value = { title: 'New team member', email: res.email, pw: res.temp_password }
    }
    form.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

const resetAsk = ref(null)
async function reset() {
  busy.value = true
  try {
    const res = await api(`/crm/team/${resetAsk.value.id}/reset-password`, { method: 'POST', body: {} })
    secret.value = { title: 'Password reset', email: res.email, pw: res.temp_password }
    resetAsk.value = null
  } catch (e) { toast.error(e.message); resetAsk.value = null } finally { busy.value = false }
}
async function copy(t) { toast.show((await copyText(t)) ? 'Copied' : 'Could not copy, select it by hand') }
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>CRM team</h1>
      <button class="btn" @click="openNew">+ Add team member</button>
    </div>

    <div class="card">
      <p v-if="loading" class="empty">Loading...</p>
      <div v-else-if="error" class="empty stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>
      <div v-else class="list">
        <div v-for="u in users" :key="u.id" class="list-row" :class="{ off: !u.is_active }">
          <div class="grow">
            <div class="title">{{ u.name }} <span v-if="u.id === auth.me?.id" class="muted small">(you)</span></div>
            <div class="small muted">{{ u.email }}</div>
          </div>
          <span class="badge" :class="{ solid: u.role === 'super_admin' }">{{ roleLabel(u.role) }}</span>
          <span v-if="!u.is_active" class="badge off">Disabled</span>
          <div class="actions">
            <button class="btn btn-outline btn-sm" @click="openEdit(u)">Edit</button>
            <button class="btn btn-outline btn-sm" @click="resetAsk = u">Reset password</button>
          </div>
        </div>
      </div>
    </div>

    <Modal v-if="form" :title="form.id ? 'Edit team member' : 'Add team member'" @close="form = null">
      <form id="teamform" class="stack" @submit.prevent="save">
        <label class="field"><span class="label">Name</span><input v-model="form.name" class="input" maxlength="80" required autofocus /></label>
        <label class="field"><span class="label">Email (login)</span><input v-model="form.email" class="input" type="email" required /></label>
        <label class="field"><span class="label">Role</span>
          <select v-model="form.role" class="input" :disabled="form.self"><option v-for="r in ROLES" :key="r.value" :value="r.value">{{ r.label }}</option></select>
          <span class="hint">Sales: leads and onboarding. Support: tickets, resets, trial extension. Finance: subscriptions, invoices, payments. Super admin: everything.</span>
        </label>
        <label v-if="form.id && !form.self" class="check"><input v-model="form.is_active" type="checkbox" /><span>Account is active</span></label>
        <p v-if="form.self" class="hint">You cannot change your own role or disable yourself.</p>
        <p v-if="!form.id" class="hint">A random temporary password is generated and shown once.</p>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="teamform" :disabled="busy">Save</button></template>
    </Modal>

    <ConfirmModal v-if="resetAsk" title="Reset password?" :message="`Create a new temporary password for ${resetAsk.name} and sign them out everywhere?`" confirm-text="Reset" :busy="busy" @confirm="reset" @close="resetAsk = null" />

    <Modal v-if="secret" :title="secret.title" @close="secret = null">
      <div class="stack">
        <p class="muted">Share this with the person now. It is shown only once; they can change it from the Password button.</p>
        <div class="cred">
          <div><span class="muted small">Login email</span><div class="bold sel">{{ secret.email }}</div></div>
          <div><span class="muted small">Temporary password</span><div class="bold sel mono">{{ secret.pw }}</div></div>
        </div>
      </div>
      <template #footer><button class="btn btn-outline" @click="copy(secret.pw)">Copy password</button><button class="btn" @click="secret = null">Done</button></template>
    </Modal>
  </div>
</template>

<style scoped>
.off { opacity: .6; }
.cred { display: grid; gap: 12px; padding: 14px; border: 1px dashed var(--c-border-strong); border-radius: 12px; }
.sel { user-select: all; word-break: break-all; font-size: 17px; }
.mono { font-family: ui-monospace, Consolas, monospace; letter-spacing: 1px; }
</style>
