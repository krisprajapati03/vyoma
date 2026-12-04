import { createApp } from 'vue'
import { createPinia } from 'pinia'
// all colors come from this ONE file (shared/theme/palette.js)
import { applyPalette, initTheme } from '@shared/theme/palette.js'
import { configureApi } from '@shared/api/client'
import '@shared/styles/base.css'
import './crm.css'
import App from './App.vue'
import router from './router'

configureApi({ prefix: 'crm' }) // each app keeps its own session
applyPalette()
initTheme()

createApp(App).use(createPinia()).use(router).mount('#app')
