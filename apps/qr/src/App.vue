<script setup>
import Toasts from '@shared/ui/Toasts.vue'
import OfflineBanner from '@shared/ui/OfflineBanner.vue'
</script>

<template>
  <OfflineBanner />
  <router-view />
  <Toasts />
</template>
