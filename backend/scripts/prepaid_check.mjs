// End-to-end check of pay-first QR orders: colour setting, quote, checkout, online payment (against a FAKE Razorpay
// on :8099), cashier-confirmed payment, kitchen, manager notifications, push subscriptions.
// Needs the API running with RAZORPAY_API_URL=http://localhost:8099 and `go run ./cmd/seed` done.
import http from 'node:http'
const PASS = process.env.SEED_PASSWORD
if (!PASS) { console.log('set SEED_PASSWORD to the password used with cmd/seed, or run scripts/run_all_checks.sh'); process.exit(1) }
const B = (process.env.API || 'http://localhost:8090') + '/api'
let pass = 0, fail = 0
const ok = (name, cond, info) => { cond ? pass++ : fail++; console.log(cond ? `  ok    ${name}` : `  FAIL  ${name} -> ${JSON.stringify(info)?.slice(0, 300)}`) }
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

// ---- fake Razorpay ----
const orders = {}; let n = 0, captures = 0
const KEYS = 'Basic ' + Buffer.from('rzp_test_check:secret-for-the-check').toString('base64')
const fake = http.createServer(async (q, s) => {
  let body = ''; for await (const c of q) body += c
  const send = (code, o) => { s.writeHead(code, { 'Content-Type': 'application/json' }); s.end(JSON.stringify(o)) }
  if (q.headers.authorization !== KEYS) return send(401, { error: {} })
  if (q.method === 'POST' && q.url === '/v1/orders') { const o = { id: 'order_' + ++n + Date.now(), ...JSON.parse(body), payments: [] }; orders[o.id] = o; return send(200, o) }
  let m
  if ((m = q.url.match(/^\/v1\/orders\/(.+)\/payments$/))) return send(200, { items: orders[m[1]].payments })
  if ((m = q.url.match(/^\/v1\/payments\/(.+)\/capture$/))) { const p = Object.values(orders).flatMap((o) => o.payments).find((x) => x.id === m[1]); p.status = 'captured'; captures++; return send(200, p) }
  send(200, { items: [] })
}).listen(8099)
const pay = (id, status = 'captured', amount = orders[id].amount, method = 'upi') => orders[id].payments.push({ id: 'pay_' + ++n + Date.now(), status, amount, currency: 'INR', method })

// ---- helpers ----
const call = async (headers, method, path, body) => {
  const r = await fetch(B + path, { method, headers: { 'Content-Type': 'application/json', ...headers }, body: body === undefined ? undefined : JSON.stringify(body) })
  const t = await r.text(); let j = null; try { j = JSON.parse(t) } catch { /* empty */ }
  return { code: r.status, j, cookie: r.headers.get('set-cookie')?.split(';')[0] }
}
let OUTLET
const staff = async (email, password, app) => {
  const t = (await call({}, 'POST', '/auth/login', { email, password, app })).j.access_token
  OUTLET ||= (await call({ Authorization: 'Bearer ' + t }, 'GET', '/me')).j.outlets[0].id
  return (m, p, b) => call({ Authorization: 'Bearer ' + t, 'X-Outlet-ID': OUTLET }, m, p, b)
}
const guest = (token) => {
  const g = { cookie: '' }
  g.call = async (m, p, b) => { const r = await call(g.cookie ? { Cookie: g.cookie } : {}, m, p, b); if (r.cookie) g.cookie = r.cookie; return r }
  g.join = () => g.call('POST', `/qr/t/${token}/join`, { guest_name: 'Asha' })
  g.quote = (items) => g.call('POST', `/qr/t/${token}/quote`, { items })
  g.buy = async (items, method) => g.call('POST', '/qr/checkout', { items, method, total: (await g.quote(items)).j.total })
  g.state = async () => (await g.call('GET', '/qr/session')).j
  return g
}

try {
  const owner = await staff('owner@demo.local', PASS, 'admin'), manager = await staff('manager@demo.local', PASS, 'admin')
  const cashier = await staff('cashier@demo.local', PASS, 'pos'), waiter = await staff('waiter@demo.local', PASS, 'pos'), kitchen = await staff('kitchen@demo.local', PASS, 'pos')
  const tickets = async () => (await kitchen('GET', '/kitchen/tickets')).j
  const notes = async (who, type) => (await who('GET', '/notifications')).j.filter((x) => x.type === type)

  console.log('== settings ==')
  const cat = (await owner('POST', '/categories', { name: 'Prepaid Cat' })).j.id
  const dosa = (await owner('POST', '/items', { category_id: cat, name: 'Prepaid Dosa', food_type: 'veg', price: 10000 })).j.id
  const water = (await owner('POST', '/items', { category_id: cat, name: 'Prepaid Water', food_type: 'none', price: 2000, outside_gst: true })).j.id
  await owner('POST', '/tables/bulk', { prefix: 'PP', count: 3, seats: 4 })
  const tables = (await owner('GET', '/tables')).j.filter((t) => t.name.startsWith('PP'))
  const o = (await owner('GET', '/outlet')).j
  ok('pay first is on by default', o.qr_pay_first === true, o)
  const put = (x) => owner('PUT', '/outlet', { ...o, qr_enabled: true, upi_id: 'democafe@okbank', ...x })
  ok('a bad colour is refused', (await put({ qr_accent: 'red;}' })).code === 400)
  ok('owner picks a colour', (await put({ qr_accent: '#0F766E' })).code === 204)
  ok('manager cannot change settings', (await manager('PUT', '/outlet', o)).code === 403)
  const old = { ...o, qr_enabled: true, upi_id: 'democafe@okbank' }; delete old.qr_accent; delete old.qr_pay_first
  await owner('PUT', '/outlet', old)
  const T = tables[0].qr_token, g = guest(T)
  const info = (await g.call('GET', `/qr/t/${T}`)).j
  ok('guest menu carries the colour (kept by an old settings screen)', info.accent === '#0f766e' && info.pay_first === true, info.accent)
  ok('guest menu carries the push key', info.push_key?.length === 87, info.push_key)

  console.log('== cashier-confirmed payment ==')
  const cart = [{ item_id: dosa, qty: 2, note: 'less oil' }, { item_id: water, qty: 1 }]
  const q = (await g.quote(cart)).j
  ok('quote has 5% GST on food only', q.subtotal === 22000 && q.tax === 1000 && q.total === 23000, q)
  ok('no gateway: UPI id and counter are offered', q.methods.join() === 'upi,counter', q.methods)
  ok('checkout before joining is refused', (await g.call('POST', '/qr/checkout', { items: cart, method: 'upi', total: q.total })).code === 403)
  const j = await g.join(); ok('guest is in without approval', j.j.status === 'active', j)
  ok('scanning alone does not occupy the table', (await owner('GET', '/tables')).j.find((t) => t.name === 'PP1').status === 'free')
  ok('the old order-without-paying route is closed', (await g.call('POST', '/qr/order', { items: cart })).code === 409)
  ok('a wrong total is refused', (await g.call('POST', '/qr/checkout', { items: cart, method: 'upi', total: 100 })).code === 409)
  ok('an online payment without a gateway is refused', (await g.call('POST', '/qr/checkout', { items: cart, method: 'online', total: q.total })).code === 400)
  ok('a table id in the request is refused', (await g.call('POST', '/qr/checkout', { items: cart, method: 'upi', total: q.total, table_id: '1' })).code === 400)
  const co = await g.buy(cart, 'upi')
  ok('checkout waits for the money', co.j.checkout?.amount === 23000 && co.j.checkout.upi_id === 'democafe@okbank' && !co.j.orders.length, co)
  ok('kitchen sees nothing before payment', !(await tickets()).some((t) => t.source === 'qr'))
  await g.call('POST', '/qr/checkout/claim')
  ok('"I have paid" does not send the order by itself', !(await tickets()).some((t) => t.source === 'qr'))
  ok('cashier is asked to confirm', (await notes(cashier, 'qr.payment')).length === 1)
  ok('a claimed payment cannot be cancelled by the guest', (await g.call('POST', '/qr/checkout/cancel')).j.checkout?.claimed === true)
  const row = (await cashier('GET', '/qr/checkouts')).j[0]
  ok('cashier sees amount and dishes', row?.amount === 23000 && row.items.length === 2 && row.claimed, row)
  ok('waiter cannot confirm money', (await waiter('POST', `/qr/checkouts/${row.id}/confirm`, { method: 'upi' })).code === 403)
  ok('confirming needs an open shift', (await cashier('POST', `/qr/checkouts/${row.id}/confirm`, { method: 'upi' })).code === 409)
  await cashier('POST', '/shifts/open', { opening_cash: 0 })
  await owner('PUT', `/items/${dosa}`, { category_id: cat, name: 'Prepaid Dosa', food_type: 'veg', price: 99900 })
  const both = await Promise.all([1, 2].map(() => cashier('POST', `/qr/checkouts/${row.id}/confirm`, { method: 'upi', reference: 'UTR1' })))
  ok('two taps on confirm make one order, also after a price change', both.map((x) => x.code).sort().join() === '204,409', both)
  let t = (await tickets()).filter((x) => x.source === 'qr')
  ok('kitchen sees the paid order once, with the note', t.length === 1 && t[0].status === 'new' && t[0].paid && t[0].items[0].note === 'less oil', t)
  ok('manager is told about the paid order', (await notes(manager, 'qr.paid')).length === 1)
  ok('kitchen is told', (await notes(kitchen, 'kot.new')).length === 1)
  const shift = (await cashier('GET', '/shifts/current')).j.shift
  ok('the money is in the cashier\'s shift at the quoted price', shift.upi_sales === 23000, shift)
  ok('table is occupied', (await owner('GET', '/tables')).j.find((x) => x.name === 'PP1').status === 'occupied')
  const ord = (await owner('GET', `/orders/${t[0].order_id}`)).j
  ok('order is paid with a tax invoice', ord.status === 'paid' && ord.bill.status === 'paid' && ord.bill.grand_total === 23000 && ord.bill.document_type === 'tax_invoice', ord)

  console.log('== privacy and ready ==')
  const friend = guest(T); await friend.join()
  ok('another phone at the table does not see this order', (await friend.state()).orders.length === 0)
  ok('a fake push address is refused', (await g.call('POST', '/qr/push', { endpoint: 'https://localhost/x', keys: { p256dh: info.push_key, auth: 'BTBZMqHH6r4Tts7J_aSIgg' } })).code === 400)
  ok('a real push address is saved', (await g.call('POST', '/qr/push', { endpoint: 'https://fcm.googleapis.com/fcm/send/check-' + Date.now(), keys: { p256dh: info.push_key, auth: 'BTBZMqHH6r4Tts7J_aSIgg' } })).code === 204)
  const mv = (id, status, who = kitchen) => who('PUT', `/kots/${id}/status`, { status })
  await mv(t[0].id, 'preparing'); ok('guest sees cooking', (await g.state()).orders[0].status === 'preparing')
  await mv(t[0].id, 'ready'); ok('guest sees ready', (await g.state()).orders[0].status === 'ready')
  ok('manager is told it is ready', (await notes(manager, 'kot.ready')).length === 1)
  ok('waiter is told it is ready', (await notes(waiter, 'kot.ready')).length === 1)
  ok('kitchen can hand over a paid order', (await mv(t[0].id, 'served')).code === 204)

  console.log('== online payment ==')
  ok('wrong keys are refused', (await owner('PUT', '/outlet/gateway', { key_id: 'rzp_test_check', key_secret: 'not-the-secret' })).code === 400)
  ok('manager cannot set keys', (await manager('PUT', '/outlet/gateway', { key_id: 'rzp_test_check', key_secret: 'secret-for-the-check' })).code === 403)
  ok('owner connects Razorpay', (await owner('PUT', '/outlet/gateway', { key_id: 'rzp_test_check', key_secret: 'secret-for-the-check' })).code === 204)
  const gw = (await owner('GET', '/outlet/gateway')).j
  ok('the secret never comes back', gw.connected && !JSON.stringify(gw).includes('secret-for'), gw)
  const g2 = guest(tables[1].qr_token); await g2.join()
  const one = [{ item_id: water, qty: 1 }]
  ok('online and counter are offered', (await g2.quote(one)).j.methods.join() === 'online,counter')
  const s1 = (await g2.buy(one, 'online')).j.checkout
  ok('Razorpay order is for the server\'s amount', orders[s1.gateway_order].amount === 2000 && s1.key_id === 'rzp_test_check', s1)
  ok('keys cannot change while a guest pays', (await owner('DELETE', '/outlet/gateway')).code === 409)
  const mine = async (tname) => (await tickets()).filter((x) => x.label === 'Table ' + tname).length
  await g2.call('POST', '/qr/checkout/check'); ok('"check" without a payment sends nothing', await mine('PP2') === 0)
  pay(s1.gateway_order, 'failed'); pay(s1.gateway_order, 'captured', 100)
  await g2.call('POST', '/qr/checkout/check'); ok('a failed or too small payment sends nothing', await mine('PP2') === 0)
  ok('cashier cannot confirm an online payment by hand', (await cashier('POST', `/qr/checkouts/${s1.ref}/confirm`, { method: 'cash' })).code === 404)
  pay(s1.gateway_order, 'authorized')
  await Promise.all([1, 2, 3].map(() => g2.call('POST', '/qr/checkout/check')))
  ok('an authorized payment is captured and sends exactly one order', await mine('PP2') === 1 && captures >= 1, captures)
  ok('guest sees it as paid', (await g2.state()).orders[0]?.paid === 2000 && !(await g2.state()).checkout)
  // closes the page right after paying / went back to the cart but the payment still went through
  const g3 = guest(tables[2].qr_token); await g3.join()
  const s2 = (await g3.buy(one, 'online')).j.checkout; await g3.call('POST', '/qr/checkout/cancel'); pay(s2.gateway_order, 'captured', 2000, 'netbanking')
  for (let i = 0; i < 30 && !(await mine('PP3')); i++) await sleep(1000)
  ok('a payment is found even when the page was closed or cancelled', await mine('PP3') === 1)
  await g3.buy(one, 'counter'); const c = (await cashier('GET', '/qr/checkouts')).j[0]
  await cashier('POST', `/qr/checkouts/${c.id}/reject`)
  ok('a declined payment tells the guest', (await g3.state()).declined === c.id)
  ok('ending the session frees the table', await (async () => { const s = (await waiter('GET', '/qr/sessions')).j.find((x) => x.table_name === 'PP1'); await waiter('POST', `/qr/sessions/${s.id}/close`); return (await owner('GET', '/tables')).j.find((x) => x.name === 'PP1').status === 'free' })())
} catch (e) { ok('no crash', false, e.stack) }
fake.closeAllConnections(); fake.close()
console.log(`\npassed: ${pass}   failed: ${fail}`)
process.exitCode = fail ? 1 : 0
