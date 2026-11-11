import { fileURLToPath } from 'node:url'
import { appConfig } from '../../shared/vite/appConfig.js'

export default appConfig({
  root: fileURLToPath(new URL('.', import.meta.url)),
  port: 5173,
  name: 'POS',
  shortName: 'POS',
  description: 'Cashier, waiter and kitchen screens',
})
