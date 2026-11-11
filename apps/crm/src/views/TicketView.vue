<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { api } from '@shared/api/client'
import { useToast } from '@shared/stores/toast'
import { useAuth } from '@/stores/auth'
import { label, fmtDateTime } from '@/lib/format'

const route = useRoute()
const toast = useToast()
const auth = useAuth()
const id = route.params.id

const d = ref(null)
const staff = ref([])
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const comment = ref('')
const canWrite = computed(() => auth.can('tickets.write'))

async function load() {
  try { d.value = await api(`/crm/tickets/${id}`); error.value = '' } catch (e) { error.value = e.message } finally { loading.value = false }
}
onMounted(async () => {
  load()
  try { staff.value = await api('/crm/staff-options') } catch { /* optional */ }
})

// change status / priority / assignee: the server takes the whole ticket, so resend the other fields
async function patch(change) {
  const t = d.value.ticket
  busy.value = true
  try {
    await api(`/crm/tickets/${id}`, {
      method: 'PUT',
      body: { subject: t.subject, description: t.description, brand_id: t.brand_id || null, outlet_id: t.outlet_id || null, priority: t.priority, status: t.status, assigned_to: t.assigned_to || null, ...change },
    })
    toast.ok('Ticket updated')
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
async function addComment() {
  if (!comment.value.trim()) return
  busy.value = true
  try {
    await api(`/crm/tickets/${id}/comments`, { method: 'POST', body: { body: comment.value } })
    comment.value = ''
    await load()
  } catch (e) { toast.error(e.message) } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <div class="page-head"><router-link to="/tickets" class="btn btn-ghost btn-sm">← Tickets</router-link></div>

    <p v-if="loading" class="empty">Loading...</p>
    <div v-else-if="error" class="card pad stack"><span class="error-text">{{ error }}</span><div><button class="btn btn-outline" @click="load">Try again</button></div></div>

    <template v-else-if="d">
      <div class="card pad stack">
        <div class="row wrap"><h1>T-{{ d.ticket.ticket_no }} · {{ d.ticket.subject }}</h1></div>
        <div class="small muted">
          <router-link v-if="d.ticket.brand_id && auth.can('brands.view')" :to="'/brands/' + d.ticket.brand_id">{{ d.ticket.brand }}</router-link>
          <span v-else>{{ d.ticket.brand || 'No restaurant' }}</span>
          <span v-if="d.ticket.outlet"> · {{ d.ticket.outlet }}</span>
          · opened {{ fmtDateTime(d.ticket.created_at) }} by {{ d.ticket.created_by || 'unknown' }}
          <span v-if="d.ticket.resolved_at"> · resolved {{ fmtDateTime(d.ticket.resolved_at) }}</span>
        </div>
        <p v-if="d.ticket.description" class="desc">{{ d.ticket.description }}</p>

        <div class="form-grid">
          <label class="field"><span class="label">Status</span>
            <select class="input" :value="d.ticket.status" :disabled="!canWrite || busy" @change="patch({ status: $event.target.value })">
              <option value="open">Open</option><option value="in_progress">In progress</option><option value="resolved">Resolved</option><option value="closed">Closed</option>
            </select>
          </label>
          <label class="field"><span class="label">Priority</span>
            <select class="input" :value="d.ticket.priority" :disabled="!canWrite || busy" @change="patch({ priority: $event.target.value })">
              <option value="low">Low</option><option value="medium">Medium</option><option value="high">High</option><option value="urgent">Urgent</option>
            </select>
          </label>
          <label class="field full"><span class="label">Assigned to</span>
            <select class="input" :value="d.ticket.assigned_to || ''" :disabled="!canWrite || busy" @change="patch({ assigned_to: $event.target.value || null })">
              <option value="">Unassigned</option><option v-for="s in staff" :key="s.id" :value="s.id">{{ s.name }}</option>
            </select>
          </label>
        </div>
      </div>

      <div class="card pad stack">
        <h3>Conversation</h3>
        <p v-if="!d.comments.length" class="muted">No comments yet.</p>
        <div v-for="c in d.comments" :key="c.id" class="comment">
          <div class="small muted">{{ c.author }} · {{ fmtDateTime(c.created_at) }}</div>
          <div class="body">{{ c.body }}</div>
        </div>
        <form v-if="canWrite" class="stack" @submit.prevent="addComment">
          <textarea v-model="comment" class="input" maxlength="4000" placeholder="Write a reply or an internal note..." />
          <div><button class="btn" :disabled="busy || !comment.trim()">Add comment</button></div>
        </form>
      </div>
    </template>
  </div>
</template>

<style scoped>
.desc { white-space: pre-wrap; padding: 10px 12px; border: 1px solid var(--c-border); border-radius: 10px; background: var(--c-surface-alt); }
.comment { padding: 10px 12px; border: 1px solid var(--c-border); border-radius: 10px; }
.comment .body { white-space: pre-wrap; }
</style>
