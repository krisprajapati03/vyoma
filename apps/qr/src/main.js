import { createApp } from 'vue'
import { createPinia } from 'pinia'
// all colors come from this ONE file (shared/theme/palette.js)
import { applyPalette, initTheme, applyAccent, qrDefault } from '@shared/theme/palette.js'
import { configureApi } from '@shared/api/client'
import '@shared/styles/base.css'
import './qr.css'
import App from './App.vue'
import router from './router'

configureApi({ prefix: 'qr' })
applyPalette()
initTheme()
let accent = ''
try { accent = localStorage.getItem('qr_accent') } catch { /* private mode */ }
applyAccent(accent || qrDefault) // the menu sets the restaurant's own colour a moment later

createApp(App).use(createPinia()).use(router).mount('#app')
