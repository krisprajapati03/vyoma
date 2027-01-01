import { fileURLToPath } from 'node:url'
import { appConfig } from '../../shared/vite/appConfig.js'

export default appConfig({
  root: fileURLToPath(new URL('.', import.meta.url)),
  port: 5174,
  name: 'Vyoma Admin',
  shortName: 'Vyoma Admin',
  description: 'Restaurant setup, staff, reports and back office',
  push: true,
})
