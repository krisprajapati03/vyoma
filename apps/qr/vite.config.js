import { fileURLToPath } from 'node:url'
import { appConfig } from '../../shared/vite/appConfig.js'

export default appConfig({
  root: fileURLToPath(new URL('.', import.meta.url)),
  port: 5176,
  name: 'Table Menu',
  shortName: 'Menu',
  description: 'Order from your table',
})
