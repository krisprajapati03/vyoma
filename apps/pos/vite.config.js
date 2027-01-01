import { fileURLToPath } from 'node:url'
import { appConfig } from '../../shared/vite/appConfig.js'

export default appConfig({
  root: fileURLToPath(new URL('.', import.meta.url)),
  port: 5173,
  name: 'Vyoma POS',
  shortName: 'Vyoma POS',
  description: 'Billing, kitchen and back office for restaurants',
  push: true,
})
