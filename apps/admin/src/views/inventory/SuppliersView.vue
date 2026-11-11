<script setup>
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'

const toast = useToast()
const rows = ref([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const form = ref(null)
const removing = ref(null)

async function load() {
  loading.value = true
  error.value = ''
  try { rows.value = await api('/stock/suppliers') } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(load)

async function run(fn, okText) {
  busy.value = true
  try { await fn(); if (okText) toast.ok(okText); await load(); return true }
  catch (e) { toast.error(e.message); return false } finally { busy.value = false }
}
const save = async () => {
  const f = form.value
  const body = { name: f.name, phone: f.phone, gstin: f.gstin, address: f.address, notes: f.notes }
  if (await run(() => api(f.id ? `/stock/suppliers/${f.id}` : '/stock/suppliers', { method: f.id ? 'PUT' : 'POST', body }), 'Supplier saved')) form.value = null
}
const confirmRemove = async () => {
  await run(() => api(`/stock/suppliers/${removing.value.id}`, { method: 'DELETE' }), 'Supplier removed')
  removing.value = null
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Suppliers</h1>
      <button class="btn" @click="form = { name: '', phone: '', gstin: '', address: '', notes: '' }">+ Add supplier</button>
    </div>

    <p v-if="loading" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack"><p class="error-text">{{ error }}</p><button class="btn btn-outline" @click="load">Try again</button></div>
    <div v-else-if="!rows.length" class="card empty">No suppliers yet. Add the people you buy from so purchases can be tracked.</div>
    <div v-else class="card">
      <div v-for="s in rows" :key="s.id" class="list-row srow">
        <div class="grow">
          <div class="title">{{ s.name }}</div>
          <div class="small muted">{{ [s.phone, s.gstin && 'GSTIN ' + s.gstin].filter(Boolean).join(' · ') || 'No contact details' }}</div>
          <div v-if="s.address" class="small muted">{{ s.address }}</div>
          <div v-if="s.notes" class="small faint">{{ s.notes }}</div>
        </div>
        <div class="actions">
          <button class="btn btn-outline btn-sm" @click="form = { ...s }">Edit</button>
          <button class="btn btn-ghost btn-sm" @click="removing = s">Delete</button>
        </div>
      </div>
    </div>

    <Modal v-if="form" :title="form.id ? 'Edit supplier' : 'New supplier'" @close="form = null">
      <form class="stack" id="supform" @submit.prevent="save">
        <label class="field"><span class="label">Name</span><input class="input" v-model="form.name" maxlength="80" required autofocus /></label>
        <div class="form-grid">
          <label class="field"><span class="label">Phone</span><input class="input" type="tel" v-model="form.phone" maxlength="20" /></label>
          <label class="field"><span class="label">GSTIN</span><input class="input" v-model="form.gstin" maxlength="15" placeholder="15 characters" /></label>
        </div>
        <label class="field"><span class="label">Address</span><textarea class="input" v-model="form.address" maxlength="300" /></label>
        <label class="field"><span class="label">Notes</span><textarea class="input" v-model="form.notes" maxlength="500" /></label>
      </form>
      <template #footer><button class="btn btn-outline" @click="form = null">Cancel</button><button class="btn" form="supform" :disabled="busy">Save</button></template>
    </Modal>

    <ConfirmModal v-if="removing" title="Delete supplier" :message="`Delete &quot;${removing.name}&quot;? Past purchases keep their records.`"
      confirm-text="Delete" :busy="busy" @confirm="confirmRemove" @close="removing = null" />
  </div>
</template>

<style scoped>
@media (max-width: 600px) {
  .srow { flex-wrap: wrap; }
  .srow .actions { width: 100%; }
}
</style>
