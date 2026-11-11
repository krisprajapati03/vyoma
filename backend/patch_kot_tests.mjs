import fs from 'node:fs'

const file = 'scripts/orders_check.sh'
let s = fs.readFileSync(file, 'utf8')

const block = `echo "== cancelling a wrong KOT =="
expect "waiter sends a KOT to table 3 by mistake" 201 $WAITER POST /orders/send "{\\"table_id\\":\\"$TC\\",\\"items\\":[{\\"item_id\\":\\"$I1\\",\\"qty\\":2}]}"
CO=$(jget id); CK=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.kots[0].id)")
expect "a reason is required" 400 $WAITER POST /kots/$CK/cancel '{"reason":""}'
expect "the kitchen cannot cancel (not its job)" 403 $KITCHEN POST /kots/$CK/cancel '{"reason":"not allowed"}'
expect "unknown KOT" 404 $WAITER POST /kots/00000000-0000-4000-8000-000000000000/cancel '{"reason":"does not exist"}'
expect "waiter cancels it (the kitchen has not started)" 200 $WAITER POST /kots/$CK/cancel '{"reason":"wrong table"}'
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.status==='cancelled'&&o.kots[0].status==='cancelled'&&o.kots[0].items.every(i=>i.status==='void')?0:1)" && ok "it was the only KOT: the order is cancelled and its items are removed" || bad "order not cancelled"
call $WAITER GET /tables; node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(t.find(x=>x.name==='OT3').status==='free'?0:1)" && ok "the table is free again" || bad "table still busy"
call $KITCHEN GET /kitchen/tickets; hasnt "the kitchen screen no longer has the ticket" "$CK"
call $KITCHEN GET /notifications; has "the kitchen was told: KOT cancelled" "kot.cancelled"
has "the kitchen sees the reason" "wrong table"
expect "cancelling the same KOT again is refused" 409 $WAITER POST /kots/$CK/cancel '{"reason":"again and again"}'

echo "-- only the wrong KOT goes, the other stays"
expect "KOT 1 (correct)" 201 $WAITER POST /orders/send "{\\"table_id\\":\\"$TC\\",\\"items\\":[{\\"item_id\\":\\"$I1\\",\\"qty\\":1}]}"
CO2=$(jget id); K1=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.kots[0].id)")
expect "KOT 2 (wrong item)" 201 $WAITER POST /orders/send "{\\"table_id\\":\\"$TC\\",\\"items\\":[{\\"item_id\\":\\"$I2\\",\\"qty\\":3}]}"
K2=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.kots[1].id)")
expect "cashier cancels the wrong KOT 2" 200 $CASHIER POST /kots/$K2/cancel '{"reason":"customer changed mind"}'
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.status==='open'&&o.subtotal===10000&&o.kots.find(k=>k.id==='$K1').status==='new'&&o.kots.find(k=>k.id==='$K2').status==='cancelled'?0:1)" && ok "the order stays open with only KOT 1 (Rs 100.00)" || bad "KOT 1 was affected"
call $WAITER GET /tables; node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(t.find(x=>x.name==='OT3').status==='occupied'?0:1)" && ok "the table is still occupied" || bad "table freed too early"

echo "-- once the kitchen has started, only a manager may cancel"
expect "kitchen starts cooking KOT 1" 204 $KITCHEN PUT /kots/$K1/status '{"status":"preparing"}'
expect "waiter can no longer cancel it" 403 $WAITER POST /kots/$K1/cancel '{"reason":"too late"}'
expect "cashier can no longer cancel it" 403 $CASHIER POST /kots/$K1/cancel '{"reason":"too late"}'
expect "manager cancels it (kitchen is told)" 200 $MANAGER POST /kots/$K1/cancel '{"reason":"customer left"}'
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.status==='cancelled'?0:1)" && ok "no KOT left: the order is cancelled" || bad "order not cancelled"
expect "a KOT of a paid order cannot be cancelled" 409 $MANAGER POST /kots/$KOT/cancel '{"reason":"already paid"}'

`
const marker = 'echo "== items sold by weight (peda, sweets) =="'
if (!s.includes(marker)) throw new Error('marker not found')
s = s.replace(marker, block + marker)
fs.writeFileSync(file, s)
console.log('KOT cancel tests added')
