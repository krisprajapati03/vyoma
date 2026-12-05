<script setup>
/**
 * Scan barcodes with the phone camera (kirana shops with the barcode plan).
 * Uses the browser's built-in BarcodeDetector (Chrome / Edge on Android and desktop). Safari on iPhone does not
 * have it yet: there the window says so, and a Bluetooth scanner still works.
 * It stays open so the cashier can scan item after item; the same barcode is not counted twice within 1.5 seconds.
 */
import { ref, onMounted, onBeforeUnmount } from 'vue'
import Modal from '@shared/ui/Modal.vue'

const emit = defineEmits(['scan', 'close'])

const video = ref(null)
const error = ref('')
const starting = ref(true)

const FORMATS = ['ean_13', 'ean_8', 'upc_a', 'upc_e', 'code_128', 'code_39', 'itf', 'codabar']
const REPEAT_MS = 1500

let stream
let timer
let busy = false
let lastCode = ''
let lastAt = 0

onMounted(async () => {
  if (!('BarcodeDetector' in window)) {
    error.value = 'This browser cannot scan with the camera. Use Chrome on Android, or a barcode scanner.'
    starting.value = false
    return
  }
  if (!navigator.mediaDevices?.getUserMedia) {
    error.value = 'The camera needs a secure (https) connection.'
    starting.value = false
    return
  }
  try {
    const detector = new window.BarcodeDetector({ formats: FORMATS })
    stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: 'environment' } }, audio: false })
    video.value.srcObject = stream
    await video.value.play()
    starting.value = false
    timer = setInterval(async () => {
      if (busy || !video.value || video.value.readyState < 2) return
      busy = true
      try {
        const found = await detector.detect(video.value)
        const code = found[0]?.rawValue?.trim()
        const now = Date.now()
        if (code && !(code === lastCode && now - lastAt < REPEAT_MS)) {
          lastCode = code
          lastAt = now
          emit('scan', code)
        }
      } catch { /* a frame that cannot be read is skipped */ } finally { busy = false }
    }, 150)
  } catch (e) {
    starting.value = false
    error.value = e?.name === 'NotAllowedError'
      ? 'Camera permission is blocked. Allow the camera for this site in the browser settings.'
      : 'The camera could not be started.'
  }
})

onBeforeUnmount(() => {
  clearInterval(timer)
  stream?.getTracks().forEach((t) => t.stop())
})
</script>

<template>
  <Modal title="Scan with camera" @close="emit('close')">
    <div class="stack">
      <p v-if="error" class="error-text">{{ error }}</p>
      <template v-else>
        <div class="frame">
          <video ref="video" playsinline muted />
          <span class="aim" />
        </div>
        <p class="muted small">{{ starting ? 'Starting the camera' : 'Point the camera at the barcode. Keep scanning, items are added one by one.' }}</p>
      </template>
    </div>
    <template #footer>
      <button class="btn" @click="emit('close')">Done</button>
    </template>
  </Modal>
</template>

<style scoped>
.frame { position: relative; border-radius: 12px; overflow: hidden; background: #000; aspect-ratio: 4 / 3; }
video { width: 100%; height: 100%; object-fit: cover; display: block; }
.aim { position: absolute; left: 10%; right: 10%; top: 35%; bottom: 35%; border: 2px solid #fff; border-radius: 10px; box-shadow: 0 0 0 9999px rgba(0, 0, 0, .35); }
</style>
