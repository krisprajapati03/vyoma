<script setup>
/**
 * Thermal printing for THIS computer. The settings are saved on this device only (each counter / kitchen PC has its own).
 * A small program, printagent.exe, runs on the computer that is wired to the printer; this screen only talks to it.
 */
import { ref, onMounted } from 'vue'
import { getPrintSettings, savePrintSettings, agentStatus, listPrinters, printRaw } from '@shared/print/agent'
import { EscPos } from '@shared/print/escpos'
import { useToast } from '@shared/stores/toast'
import Modal from '@shared/ui/Modal.vue'

const emit = defineEmits(['close'])
const toast = useToast()
const f = ref(getPrintSettings())
const agent = ref(null)       // null = not checked, { ok, error? }
const printers = ref([])
const busy = ref(false)

async function check() {
  busy.value = true
  agent.value = await agentStatus()
  if (agent.value.ok) {
    const r = await listPrinters()
    printers.value = r.printers
  }
  busy.value = false
}
onMounted(check)

function save() {
  savePrintSettings({ ...f.value, width: Number(f.value.width) === 32 ? 32 : 48, copies: Math.min(5, Math.max(1, Number(f.value.copies) || 1)) })
  toast.ok('Print settings saved on this computer')
  emit('close')
}

async function test(key) {
  savePrintSettings({ ...f.value })
  const p = new EscPos(Number(f.value.width) === 32 ? 32 : 48)
  p.align('center').bold().println('TEST PRINT').bold(false).println(key === 'billPrinter' ? 'Bill printer' : 'Kitchen printer').align('left').rule()
  p.println('If you can read this, printing works.').feed(2)
  const r = await printRaw(f.value[key], p.cut().toBase64(), 1)
  if (r.ok) toast.ok('Test sent'); else toast.error(r.error)
}
</script>

<template>
  <Modal title="Printer settings" wide @close="emit('close')">
    <div class="stack">
      <label class="row sw"><span class="switch"><input type="checkbox" v-model="f.enabled" /><span /></span>
        <span><b>Print on a thermal printer from this computer</b><br /><span class="small muted">Off: the browser print dialog is used.</span></span>
      </label>

      <div class="card pad stack">
        <div class="row">
          <b class="grow">Print agent</b>
          <span v-if="agent" class="badge" :class="agent.ok ? 'solid' : 'off'">{{ agent.ok ? 'Running' : 'Not running' }}</span>
          <button class="btn btn-outline btn-sm" :disabled="busy" @click="check">Check</button>
        </div>
        <p v-if="agent && !agent.ok" class="small">{{ agent.error }}</p>
        <p class="hint">printagent.exe must be running on the computer the printer is connected to.</p>
        <label class="field"><span class="label">Agent address</span>
          <input class="input" v-model="f.agentUrl" autocapitalize="off" />
        </label>
      </div>

      <div class="form-grid">
        <label class="field"><span class="label">Bill printer</span>
          <input class="input" v-model="f.billPrinter" list="plist" placeholder="Printer name or tcp://192.168.1.50:9100" autocapitalize="off" />
        </label>
        <label class="field"><span class="label">Kitchen (KOT) printer</span>
          <input class="input" v-model="f.kotPrinter" list="plist" placeholder="Printer name or tcp://192.168.1.51:9100" autocapitalize="off" />
        </label>
        <datalist id="plist"><option v-for="p in printers" :key="p" :value="p" /></datalist>
        <div class="row"><button class="btn btn-outline btn-sm" :disabled="!f.billPrinter" @click="test('billPrinter')">Test bill printer</button></div>
        <div class="row"><button class="btn btn-outline btn-sm" :disabled="!f.kotPrinter" @click="test('kotPrinter')">Test kitchen printer</button></div>
        <label class="field"><span class="label">Paper</span>
          <select class="input" v-model="f.width"><option :value="48">80 mm</option><option :value="32">58 mm</option></select>
        </label>
        <label class="field"><span class="label">Bill copies</span>
          <input class="input" type="number" min="1" max="5" v-model="f.copies" />
        </label>
      </div>

      <label class="check"><input type="checkbox" v-model="f.autoPrintBill" /><span>Print the bill automatically after payment</span></label>
      <label class="check"><input type="checkbox" v-model="f.autoPrintKot" /><span>Print KOTs automatically (on the kitchen screen: every new KOT. On the POS: the KOTs sent from this screen)</span></label>
    </div>
    <template #footer>
      <button class="btn btn-outline" @click="emit('close')">Cancel</button>
      <button class="btn" @click="save">Save</button>
    </template>
  </Modal>
</template>
