<script setup>
import Modal from './Modal.vue'
defineProps({ title: { type: String, default: 'Are you sure?' }, message: String, confirmText: { type: String, default: 'Confirm' }, busy: Boolean })
defineEmits(['confirm', 'close'])
</script>

<template>
  <Modal :title="title" @close="$emit('close')">
    <p>{{ message }}</p>
    <template #footer>
      <button class="btn btn-outline" @click="$emit('close')">Cancel</button>
      <button class="btn" :disabled="busy" @click="$emit('confirm')">{{ confirmText }}</button>
    </template>
  </Modal>
</template>
