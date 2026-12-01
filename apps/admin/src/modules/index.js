import orders from './orders.js'
import inventory from './inventory.js'
import hr from './hr.js'
import reports from './reports.js'
import loyalty from './loyalty.js'

export const modules = [orders, inventory, hr, reports, loyalty]
export const moduleRoutes = modules.flatMap((m) => m.routes)
export const moduleNav = modules.flatMap((m) => m.nav)
