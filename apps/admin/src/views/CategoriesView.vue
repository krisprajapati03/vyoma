<script setup>
import { ref, onMounted } from 'vue'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'
import ConfirmModal from '@shared/ui/ConfirmModal.vue'

const toast = useToast()
const rows = ref([])
const loading = ref(true)
const form = ref(null)      // { id?, name, sort_order }
const removing = ref(null)
const busy = ref(false)

async function load() {
  loading.value = true
  try { rows.value = await api('/categories') } catch (e) { toast.error(e.message) } finally { loading.value = false }
}
onMounted(load)

const openNew = () => { form.value = { name: '', sort_order: rows.value.length + 1 } }
const openEdit = (c) => { form.value = { id: c.id, name: c.name, sort_order: c.sort_order } }

async function save() {
  busy.value = true
  try {
    const body = { name: form.value.name, sort_order: Number(form.value.sort_order) || 0 }
    if (form.value.id) await api(`/categories/${form.value.id}`, { method: 'PUT', body })
    else await api('/categories', { method: 'POST', body })
    toast.ok('Saved')
    form.value = null
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}

async function remove() {
  busy.value = true
  try {
    await api(`/categories/${removing.value.id}`, { method: 'DELETE' })
    toast.ok('Category removed')
    removing.value = null
    await load()
  } catch (e) { toast.error(e.message); removing.value = null } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>Categories</h1>
      <button class="btn" @click="openNew">+ Add category</button>
    </div>

    <div class="card">
      <p v-if="loading" class="empty">Loading...</p>
      <p v-else-if="!rows.length" class="empty">No categories yet. Add your first one, for example "Starters".</p>
      <div v-else class="list">
        <div v-for="c in rows" :key="c.id" class="list-row">
          <div class="grow">
            <div class="title">{{ c.name }}</div>
            <div class="small muted">{{ c.item_count }} item{{ c.item_count === 1 ? '' : 's' }} · order {{ c.sort_order }}</div>
          </div>
          <div class="actions">
            <button class="btn btn-outline btn-sm" @click="openEdit(c)">Edit</button>
            <button class="btn btn-ghost btn-sm" @click="removing = c">Delete</button>
          </div>
        </div>
      </div>
    </div>

    <Modal v-if="form" :title="form.id ? 'Edit category' : 'New category'" @close="form = null">
      <form class="stack" id="catform" @submit.prevent="save">
        <label class="field"><span class="label">Name</span>
          <input class="input" v-model="form.name" maxlength="80" required autofocus placeholder="e.g. Main Course" />
        </label>
        <label class="field"><span class="label">Show order</span>
          <input class="input" type="number" v-model="form.sort_order" min="0" />
          <span class="hint">Smaller numbers show first in the POS.</span>
        </label>
      </form>
      <template #footer>
        <button class="btn btn-outline" @click="form = null">Cancel</button>
        <button class="btn" form="catform" :disabled="busy">Save</button>
      </template>
    </Modal>

    <ConfirmModal v-if="removing" title="Delete category" :message="`Delete &quot;${removing.name}&quot;? It must have no items.`"
      confirm-text="Delete" :busy="busy" @confirm="remove" @close="removing = null" />
  </div>
</template>
