import { createApp } from 'vue'
import { createPinia } from 'pinia'
// all colors come from this ONE file (shared/theme/palette.js)
import { applyPalette, initTheme, applyAccent } from '@shared/theme/palette.js'
import { configureApi } from '@shared/api/client'
import '@shared/styles/base.css'
import './qr.css'
import App from './App.vue'
import router from './router'

configureApi({ prefix: 'qr' })
applyPalette()
initTheme()
try { applyAccent(localStorage.getItem('qr_accent')) } catch { /* the menu sets it a moment later */ }

createApp(App).use(createPinia()).use(router).mount('#app')
