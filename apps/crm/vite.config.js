import { fileURLToPath } from 'node:url'
import { appConfig } from '../../shared/vite/appConfig.js'

export default appConfig({
  root: fileURLToPath(new URL('.', import.meta.url)),
  port: 5175,
  name: 'Vyoma CRM',
  shortName: 'Vyoma CRM',
  description: 'Leads, restaurants, plans and subscriptions',
})
