#!/usr/bin/env bash
: "${SEED_PASSWORD:?set it to the password used with cmd/seed, or run scripts/run_all_checks.sh}"
# End-to-end check of orders, KOT, kitchen, billing, payment, shifts, QR ordering and notifications.
# Needs the API running and `go run ./cmd/seed` done.   Usage: bash scripts/orders_check.sh
B=${API:-http://localhost:8080}
pass=0; fail=0
J='Content-Type: application/json'
JAR=$(mktemp -d)

login() { curl -s -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\",\"app\":\"$3\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/'; }
OWNER=$(login owner@demo.local $SEED_PASSWORD admin);  MANAGER=$(login manager@demo.local $SEED_PASSWORD admin)
CASHIER=$(login cashier@demo.local $SEED_PASSWORD pos); WAITER=$(login waiter@demo.local $SEED_PASSWORD pos); KITCHEN=$(login kitchen@demo.local $SEED_PASSWORD pos)
OUTLET=$(curl -s $B/api/me -H "Authorization: Bearer $OWNER" | sed -E 's/.*"outlets":\[\{"id":"([^"]+)".*/\1/')

# call <token> <method> <path> [body]  -> sets CODE and body in .oc_out
call() {
  local tok=$1 m=$2 p=$3 body=$4
  if [ -n "$body" ]; then CODE=$(curl -s -o .oc_out -w "%{http_code}" -X $m "$B/api$p" -H "Authorization: Bearer $tok" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "$body")
  else CODE=$(curl -s -o .oc_out -w "%{http_code}" -X $m "$B/api$p" -H "Authorization: Bearer $tok" -H "X-Outlet-ID: $OUTLET"); fi
}
ok()   { pass=$((pass+1)); echo "  ok    $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL  $1  -> $(head -c 220 .oc_out)"; }
expect() { # label want token method path [body]
  local label=$1 want=$2; shift 2; call "$@"
  if [ "$CODE" = "$want" ]; then ok "$label ($CODE)"; else bad "$label: wanted $want got $CODE"; fi
}
has()  { if grep -q "$2" .oc_out; then ok "$1"; else bad "$1 (missing $2)"; fi; }
hasnt(){ if grep -q "$2" .oc_out; then bad "$1 (found $2)"; else ok "$1"; fi; }
jget() { node -e "let s=require('fs').readFileSync('.oc_out','utf8');let o;try{o=JSON.parse(s)}catch(e){console.log('');process.exit()};let v=(function(p){return p.split('.').reduce((a,k)=>a==null?a:a[k],o)})(process.argv[1]);console.log(v==null?'':v)" "$1"; }

echo "== setup: menu, tables, QR on =="
call $OWNER POST /categories '{"name":"Orders Cat"}'; CAT=$(jget id)
call $OWNER POST /items "{\"category_id\":\"$CAT\",\"name\":\"Order Dosa\",\"food_type\":\"veg\",\"price\":10000}"; I1=$(jget id)
call $OWNER POST /items "{\"category_id\":\"$CAT\",\"name\":\"Order Water\",\"food_type\":\"none\",\"price\":2000,\"outside_gst\":true}"; I2=$(jget id)
call $OWNER POST /tables/bulk '{"prefix":"OT","count":4,"seats":4}'
call $OWNER GET /tables
T1=$(node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));const x=t.filter(a=>a.name.startsWith('OT'));console.log(x[0].id+' '+x[1].id+' '+x[2].id+' '+x[0].qr_token)")
TA=$(echo $T1 | cut -d' ' -f1); TB=$(echo $T1 | cut -d' ' -f2); TC=$(echo $T1 | cut -d' ' -f3); QRT=$(echo $T1 | cut -d' ' -f4)
call $OWNER GET /outlet
BODY=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));o.qr_enabled=true;o.qr_auto_accept=false;o.qr_pay_first=false;o.upi_id='democafe@okbank';console.log(JSON.stringify(o))")
expect "owner enables QR ordering + UPI" 204 $OWNER PUT /outlet "$BODY"

echo "== waiter takes an order: table first =="
expect "send without table or type refused" 400 $WAITER POST /orders/send "{\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
expect "unknown table refused" 404 $WAITER POST /orders/send "{\"table_id\":\"999999999\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
expect "qty 0 refused" 400 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$I1\",\"qty\":0}]}"
expect "waiter sends KOT #1" 201 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$I1\",\"qty\":2,\"note\":\"less spicy\"},{\"item_id\":\"$I2\",\"qty\":1}]}"
ORDER=$(jget id); has "order label is the table" "Table OT1"
expect "waiter adds KOT #2 to the same order" 201 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
if [ "$(jget id)" = "$ORDER" ]; then ok "same table keeps ONE order"; else bad "second KOT created a new order"; fi
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.kots.length===2&&o.subtotal===32000?0:1)" && ok "order has 2 KOTs, subtotal 320.00" || bad "kots/subtotal wrong"
call $WAITER GET /tables; has "table is occupied" '"status":"occupied"'
call $CASHIER GET /orders/active; has "cashier sees the running table" "Table OT1"

echo "== kitchen =="
expect "kitchen lists tickets" 200 $KITCHEN GET /kitchen/tickets
has "ticket shows note" "less spicy"; KOT=$(node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(t[0].id)")
expect "kitchen starts cooking" 204 $KITCHEN PUT /kots/$KOT/status '{"status":"preparing"}'
expect "kitchen cannot mark served" 409 $KITCHEN PUT /kots/$KOT/status '{"status":"served"}'
expect "waiter cannot mark preparing" 409 $WAITER PUT /kots/$KOT/status '{"status":"preparing"}'
expect "kitchen marks ready" 204 $KITCHEN PUT /kots/$KOT/status '{"status":"ready"}'
call $WAITER GET /notifications; has "waiter was told it is ready" "kot.ready"
call $KITCHEN GET /notifications; has "kitchen got the new-order notification" "kot.new"
expect "waiter serves it" 204 $WAITER PUT /kots/$KOT/status '{"status":"served"}'

echo "== bill requested, then billing rules =="
expect "waiter requests the bill" 204 $WAITER POST /orders/$ORDER/request-bill
call $CASHIER GET /notifications; has "cashier got bill.requested" "bill.requested"
call $WAITER GET /tables; has "table shows bill requested" "bill_requested"
expect "waiter cannot generate a bill" 403 $WAITER POST /orders/$ORDER/bill '{}'
call $CASHIER POST /orders/$ORDER/bill '{}'
BILL=$(jget bill.id); INV=$(jget bill.invoice_no); TOTAL=$(jget bill.grand_total)
echo "        bill $INV total=$TOTAL paise"
call $CASHIER POST /bills/$BILL/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$TOTAL}]}"
if [ "$CODE" = "409" ]; then ok "paying with no open shift is refused (409)"; else bad "pay without shift got $CODE"; fi
expect "cashier opens shift (cash 500.00)" 201 $CASHIER POST /shifts/open '{"opening_cash":50000}'
expect "second open shift refused" 409 $CASHIER POST /shifts/open '{"opening_cash":0}'
expect "waiter cannot open a shift" 403 $WAITER POST /shifts/open '{"opening_cash":0}'

echo "== GST maths on the saved bill =="
# items: 3 x 100.00 taxable + 1 x 20.00 water outside GST. 10% discount, 5% GST
call $CASHIER POST /orders/$ORDER/bill '{"discount_type":"percent","discount_value":1000}'
node -e "const b=JSON.parse(require('fs').readFileSync('.oc_out','utf8')).bill;
// subtotal 32000 ; discount 3200 ; gst part 30000-> 27000 after discount (pro rata) ; tax 1350 ; water 1800 ; total 27000+1350+1800=30150 -> round 30200
console.log(JSON.stringify({sub:b.subtotal,disc:b.discount_amount,tax:b.taxable_value,cgst:b.cgst,sgst:b.sgst,non:b.non_gst_amount,ro:b.round_off,tot:b.grand_total}));
process.exit(b.subtotal===32000&&b.discount_amount===3200&&b.taxable_value===27000&&b.cgst+b.sgst===1350&&b.non_gst_amount===1800&&b.grand_total===30200?0:1)" && ok "discount, GST, non-GST item and round-off are right" || bad "bill maths wrong"
BILL2=$(jget bill.id); TOTAL=$(jget bill.grand_total)
if [ "$BILL2" = "$BILL" ]; then ok "regenerating keeps the same bill/invoice number"; else bad "invoice number changed"; fi
expect "waiter cannot discount" 403 $WAITER POST /orders/$ORDER/bill '{"discount_type":"flat","discount_value":100}'

echo "== payment =="
expect "wrong total refused" 400 $CASHIER POST /bills/$BILL/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":100}]}"
expect "bad method refused" 400 $CASHIER POST /bills/$BILL/pay "{\"payments\":[{\"method\":\"bitcoin\",\"amount\":$TOTAL}]}"
expect "stale expected total refused" 409 $CASHIER POST /bills/$BILL/pay "{\"expected_total\":1,\"payments\":[{\"method\":\"cash\",\"amount\":$TOTAL}]}"
HALF=$((TOTAL/2)); REST=$((TOTAL-HALF))
expect "split payment cash + UPI accepted" 200 $CASHIER POST /bills/$BILL/pay "{\"expected_total\":$TOTAL,\"payments\":[{\"method\":\"cash\",\"amount\":$HALF},{\"method\":\"upi\",\"amount\":$REST,\"reference\":\"UPI123\"}]}"
has "bill is paid" '"status":"paid"'
expect "paying twice refused" 409 $CASHIER POST /bills/$BILL/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$TOTAL}]}"
call $WAITER GET /tables; node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(t.find(x=>x.name==='OT1').status==='free'?0:1)" && ok "table is free again" || bad "table not freed"
expect "adding items to a paid order starts a NEW order" 201 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
if [ "$(jget id)" != "$ORDER" ]; then ok "new order created for the table"; else bad "reused the paid order"; fi
NEWORDER=$(jget id); call $MANAGER POST /orders/$NEWORDER/cancel '{"reason":"customer left"}'

echo "== shift close =="
call $CASHIER GET /shifts/current; has "shift shows cash sales" "cash_sales"
expect "close shift" 200 $CASHIER POST /shifts/close "{\"closing_cash\":$((50000+HALF))}"
node -e "const s=JSON.parse(require('fs').readFileSync('.oc_out','utf8')).shift;process.exit(s.difference===0&&s.expected_cash===50000+$HALF?0:1)" && ok "expected cash = opening + cash sales, difference 0" || bad "shift maths wrong"
call $CASHIER POST /shifts/open '{"opening_cash":20000}'

echo "== void, cancel, move, merge =="
call $WAITER POST /orders/send "{\"table_id\":\"$TB\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1},{\"item_id\":\"$I2\",\"qty\":1}]}"; OB=$(jget id); LINE=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.kots[0].items.find(i=>i.name==='Order Water').id)")
expect "cashier cannot void" 403 $CASHIER POST /orders/$OB/items/$LINE/void '{"reason":"mistake"}'
expect "void needs a reason" 400 $MANAGER POST /orders/$OB/items/$LINE/void '{"reason":""}'
expect "manager voids an item" 200 $MANAGER POST /orders/$OB/items/$LINE/void '{"reason":"customer changed mind"}'
has "void reason is kept" "customer changed mind"
call $WAITER POST /orders/send "{\"table_id\":\"$TC\",\"items\":[{\"item_id\":\"$I1\",\"qty\":3}]}"; OC=$(jget id)
expect "move to a busy table refused" 409 $WAITER POST /orders/$OB/move "{\"table_id\":\"$TC\"}"
expect "merge two running tables" 200 $WAITER POST /orders/$OB/merge "{\"from_order_id\":\"$OC\"}"
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log('     merged: subtotal='+o.subtotal+' lines='+o.active_items+' kots='+o.kots.length);process.exit(o.subtotal===40000&&o.active_items===2?0:1)" && ok "merged order has all items" || bad "merge lost items"
call $WAITER GET /tables; node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(t.find(x=>x.name==='OT3').status==='free'?0:1)" && ok "merged-away table is free" || bad "merged table not freed"
expect "move to a free table" 200 $WAITER POST /orders/$OB/move "{\"table_id\":\"$TC\"}"
expect "waiter cannot cancel a whole order" 403 $WAITER POST /orders/$OB/cancel '{"reason":"test finished"}'
expect "manager cancels the order" 200 $MANAGER POST /orders/$OB/cancel '{"reason":"test finished"}'
has "the answer carries a cancel slip for printing" '"cancel_slip"'
call $WAITER GET /tables; node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(t.filter(x=>x.name.startsWith('OT')&&x.status!=='free').length===0?0:1)" && ok "all test tables free" || bad "tables left busy"
expect "manager sees order history" 200 $MANAGER GET "/orders"
has "history lists invoice" "$INV"
expect "bad date refused" 400 $MANAGER GET "/orders?from=nope"

echo "== bill search (cashier) and active-order fields =="
expect "cashier finds the bill by invoice no" 200 $CASHIER GET "/bills/find?q=$(node -e "console.log(encodeURIComponent('$INV'))")"
has "search returns that invoice" "$INV"
expect "empty search returns nothing" 200 $CASHIER GET "/bills/find?q="
expect "waiter cannot search bills" 403 $WAITER GET "/bills/find?q=1"
expect "kitchen cannot search bills" 403 $KITCHEN GET "/bills/find?q=1"
expect "waiter starts an order on table 3" 201 $WAITER POST /orders/send "{\"table_id\":\"$TC\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
SA=$(jget id)
expect "active orders carry cooking_kots and bill_id" 200 $CASHIER GET /orders/active
has "cooking_kots field is there" '"cooking_kots"'
has "bill_id field is there" '"bill_id"'
expect "cashier cancels that test order" 200 $CASHIER POST /orders/$SA/cancel '{"reason":"search test done"}'

echo "== cancelling a wrong KOT =="
expect "waiter sends a KOT to table 3 by mistake" 201 $WAITER POST /orders/send "{\"table_id\":\"$TC\",\"items\":[{\"item_id\":\"$I1\",\"qty\":2}]}"
CO=$(jget id); CK=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.kots[0].id)")
expect "a reason is required" 400 $WAITER POST /kots/$CK/cancel '{"reason":""}'
expect "the kitchen cannot cancel (not its job)" 403 $KITCHEN POST /kots/$CK/cancel '{"reason":"not allowed"}'
expect "unknown KOT" 404 $WAITER POST /kots/999999999/cancel '{"reason":"does not exist"}'
expect "waiter cancels it (the kitchen has not started)" 200 $WAITER POST /kots/$CK/cancel '{"reason":"wrong table"}'
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.status==='cancelled'&&o.kots[0].status==='cancelled'&&o.kots[0].items.every(i=>i.status==='void')?0:1)" && ok "it was the only KOT: the order is cancelled and its items are removed" || bad "order not cancelled"
call $WAITER GET /tables; node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(t.find(x=>x.name==='OT3').status==='free'?0:1)" && ok "the table is free again" || bad "table still busy"
call $KITCHEN GET /kitchen/tickets; hasnt "the kitchen screen no longer has the ticket" "$CK"
call $KITCHEN GET /notifications; has "the kitchen was told: KOT cancelled" "kot.cancelled"
has "the kitchen sees the reason" "wrong table"
expect "cancelling the same KOT again is refused" 409 $WAITER POST /kots/$CK/cancel '{"reason":"again and again"}'

echo "-- only the wrong KOT goes, the other stays"
expect "KOT 1 (correct)" 201 $WAITER POST /orders/send "{\"table_id\":\"$TC\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
CO2=$(jget id); K1=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.kots[0].id)")
expect "KOT 2 (wrong item)" 201 $WAITER POST /orders/send "{\"table_id\":\"$TC\",\"items\":[{\"item_id\":\"$I2\",\"qty\":3}]}"
K2=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.kots[1].id)")
expect "cashier cancels the wrong KOT 2" 200 $CASHIER POST /kots/$K2/cancel '{"reason":"customer changed mind"}'
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));const s=o.cancel_slip;process.exit(s&&s.kind==='kot'&&s.kot_nos.length===1&&s.items.length===1&&s.items[0].name==='Order Water'&&s.items[0].qty===3&&s.reason==='customer changed mind'&&s.by&&s.outlet.name?0:1)" && ok "the cancel slip lists only KOT 2 (3 x Order Water), reason, who and the outlet" || bad "cancel slip wrong"
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.status==='open'&&o.subtotal===10000&&o.kots.find(k=>k.id==='$K1').status==='new'&&o.kots.find(k=>k.id==='$K2').status==='cancelled'?0:1)" && ok "the order stays open with only KOT 1 (Rs 100.00)" || bad "KOT 1 was affected"
call $WAITER GET /tables; node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(t.find(x=>x.name==='OT3').status==='occupied'?0:1)" && ok "the table is still occupied" || bad "table freed too early"

echo "-- once the kitchen has started: waiter may not, cashier / manager may (a slip is printed)"
expect "kitchen starts cooking KOT 1" 204 $KITCHEN PUT /kots/$K1/status '{"status":"preparing"}'
expect "waiter can no longer cancel it" 403 $WAITER POST /kots/$K1/cancel '{"reason":"too late"}'
expect "kitchen cannot cancel it" 403 $KITCHEN POST /kots/$K1/cancel '{"reason":"not my job"}'
expect "cashier cancels it (kitchen is told)" 200 $CASHIER POST /kots/$K1/cancel '{"reason":"customer left"}'
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));const s=o.cancel_slip;process.exit(o.status==='cancelled'&&s&&s.kind==='kot'&&s.reason==='customer left'&&s.items.length===1&&s.items[0].name==='Order Dosa'&&s.by&&s.outlet.name?0:1)" && ok "no KOT left: the order is cancelled and the slip lists what to stop (item, reason, who)" || bad "order not cancelled or slip wrong"
expect "a KOT of a paid order cannot be cancelled" 409 $MANAGER POST /kots/$KOT/cancel '{"reason":"already paid"}'

echo "-- cashier cancels a whole order (several KOTs, one already cooking)"
expect "KOT 1" 201 $WAITER POST /orders/send "{\"table_id\":\"$TC\",\"items\":[{\"item_id\":\"$I1\",\"qty\":2}]}"
CO3=$(jget id); K3=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.kots[0].id)")
expect "KOT 2" 201 $WAITER POST /orders/send "{\"table_id\":\"$TC\",\"items\":[{\"item_id\":\"$I2\",\"qty\":1}]}"
expect "kitchen starts cooking KOT 1" 204 $KITCHEN PUT /kots/$K3/status '{"status":"preparing"}'
expect "a reason is required" 400 $CASHIER POST /orders/$CO3/cancel '{"reason":""}'
expect "waiter cannot cancel the order" 403 $WAITER POST /orders/$CO3/cancel '{"reason":"not allowed"}'
expect "cashier cancels the whole order" 200 $CASHIER POST /orders/$CO3/cancel '{"reason":"customer walked out"}'
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));const s=o.cancel_slip;process.exit(o.status==='cancelled'&&o.kots.every(k=>k.status==='cancelled')&&s&&s.kind==='order'&&s.kot_nos.length===2&&s.items.length===2&&s.reason==='customer walked out'&&s.by?0:1)" && ok "order and both KOTs are cancelled; the slip lists both KOTs and both items" || bad "whole-order cancel or slip wrong"
call $WAITER GET /tables; node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(t.find(x=>x.name==='OT3').status==='free'?0:1)" && ok "the table is free again" || bad "table still busy"
call $KITCHEN GET /notifications; has "the kitchen was told the order is cancelled" "Order cancelled"
expect "cancelling it again is refused" 409 $CASHIER POST /orders/$CO3/cancel '{"reason":"again and again"}'

echo "== items sold by weight (peda, sweets) =="
expect "bad sold_by refused" 400 $OWNER POST /items "{\"category_id\":\"$CAT\",\"name\":\"Bad\",\"food_type\":\"veg\",\"price\":100,\"sold_by\":\"litre\"}"
call $OWNER POST /items "{\"category_id\":\"$CAT\",\"name\":\"Order Peda\",\"food_type\":\"veg\",\"price\":52000,\"sold_by\":\"weight\"}"; IW=$(jget id)
call $CASHIER GET /menu; node -e "const m=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(m.items.find(i=>i.name==='Order Peda').sold_by==='weight'?0:1)" && ok "menu tells the POS this item is sold by weight" || bad "menu has no sold_by"
expect "weighed item without weight or amount refused" 400 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"items\":[{\"item_id\":\"$IW\",\"qty\":1}]}"
expect "both weight and amount refused" 400 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"items\":[{\"item_id\":\"$IW\",\"weight_g\":250,\"amount\":10000}]}"
expect "weight under 10 g refused" 400 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"items\":[{\"item_id\":\"$IW\",\"weight_g\":5}]}"
expect "weight on a normal item refused" 400 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1,\"weight_g\":250}]}"
expect "customer orders 250 g" 201 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"items\":[{\"item_id\":\"$IW\",\"weight_g\":250}]}"
WO=$(jget id)
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));const l=o.kots[0].items[0];console.log('     250 g of Rs 520/kg -> line amount '+l.unit_price+' paise, weight '+l.weight_g);process.exit(l.weight_g===250&&l.unit_price===13000&&o.subtotal===13000?0:1)" && ok "250 g of Rs 520/kg costs exactly Rs 130" || bad "250 g price wrong"
expect "same customer also wants Rs 100 worth" 201 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"order_id\":\"$WO\",\"items\":[{\"item_id\":\"$IW\",\"amount\":10000}]}"
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));const l=o.kots[1].items[0];console.log('     Rs 100 -> '+l.weight_g+' g, subtotal '+o.subtotal);process.exit(l.weight_g===192&&l.unit_price===10000&&o.subtotal===23000?0:1)" && ok "Rs 100 worth is billed as exactly Rs 100 (about 192 g)" || bad "amount order wrong"
call $CASHIER POST /orders/$WO/bill '{}'; WB=$(jget bill.id); WT=$(jget bill.grand_total)
node -e "const d=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));const w=d.lines.map(l=>l.weight_g).sort().join(',');console.log('     bill lines weights: '+w+' total '+d.bill.grand_total);process.exit(w==='192,250'&&d.bill.subtotal===23000&&d.bill.cgst+d.bill.sgst===1150?0:1)" && ok "bill shows both weights, GST 5% on Rs 230" || bad "bill wrong"
expect "weighed order is paid" 200 $CASHIER POST /bills/$WB/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$WT}]}"

echo "== takeaway =="
expect "takeaway order" 201 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"customer_name\":\"Ravi\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
has "label is Takeaway" "Takeaway #"; TW=$(jget id)
call $CASHIER POST /orders/$TW/bill '{}'; TB1=$(jget bill.id); TT=$(jget bill.grand_total)
expect "takeaway paid by card" 200 $CASHIER POST /bills/$TB1/pay "{\"payments\":[{\"method\":\"card\",\"amount\":$TT}]}"

echo "== takeaway direct billing (admin switch, no KOT to the kitchen) =="
call $CASHIER GET /me; has "switch is OFF by default" '"takeaway_direct":false'
call $OWNER GET /outlet
DBODY=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));o.takeaway_direct=true;console.log(JSON.stringify(o))")
expect "cashier cannot change the switch" 403 $CASHIER PUT /outlet "$DBODY"
expect "owner turns direct billing ON" 204 $OWNER PUT /outlet "$DBODY"
call $OWNER GET /outlet; has "setting is saved" '"takeaway_direct":true'
call $CASHIER GET /me; has "POS sees the switch in /me" '"takeaway_direct":true'
expect "direct takeaway order" 201 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"items\":[{\"item_id\":\"$I1\",\"qty\":2}]}"
DT=$(jget id); DKOT=$(jget kots.0.id)
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.kots.length===1&&o.kots[0].status==='served'&&o.subtotal===20000?0:1)" && ok "KOT is already served, subtotal 200.00" || bad "direct KOT status/subtotal wrong"
call $KITCHEN GET /kitchen/tickets; hasnt "kitchen never sees the direct takeaway" "$DKOT"
call $CASHIER GET /orders/active; has "order shows in the takeaway list" "$DT"
expect "delivery is not affected" 201 $CASHIER POST /orders/send "{\"order_type\":\"delivery\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
DV=$(jget id); DVKOT=$(jget kots.0.id)
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.kots[0].status==='new'?0:1)" && ok "delivery KOT is a normal new KOT" || bad "delivery KOT wrong"
call $KITCHEN GET /kitchen/tickets; has "kitchen sees the delivery KOT" "$DVKOT"
expect "dine-in is not affected" 201 $CASHIER POST /orders/send "{\"table_id\":\"$TC\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
DIN=$(jget id); DINKOT=$(jget kots.0.id)
call $KITCHEN GET /kitchen/tickets; has "kitchen sees the dine-in KOT" "$DINKOT"
call $CASHIER POST /orders/$DT/bill '{}'; DB1=$(jget bill.id); DTOT=$(jget bill.grand_total)
expect "direct takeaway paid at once (cash)" 200 $CASHIER POST /bills/$DB1/pay "{\"expected_total\":$DTOT,\"payments\":[{\"method\":\"cash\",\"amount\":$DTOT}]}"
has "direct bill is paid" '"status":"paid"'
call $CASHIER GET /orders/$DT; has "order is paid" '"status":"paid"'
call $CASHIER GET /orders/active; hasnt "paid takeaway left the running list" "$DT"
call $MANAGER POST /orders/$DV/cancel '{"reason":"test"}'; call $MANAGER POST /orders/$DIN/cancel '{"reason":"test"}'
OFFBODY=$(echo "$DBODY" | sed 's/"takeaway_direct":true/"takeaway_direct":false/')
expect "owner turns direct billing OFF" 204 $OWNER PUT /outlet "$OFFBODY"
call $OWNER GET /outlet; has "switch is OFF again" '"takeaway_direct":false'
expect "takeaway is a normal KOT again" 201 $CASHIER POST /orders/send "{\"order_type\":\"takeaway\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"
TK2=$(jget id); TK2KOT=$(jget kots.0.id)
node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));process.exit(o.kots[0].status==='new'?0:1)" && ok "KOT is new (kitchen flow)" || bad "KOT should be new when the switch is off"
call $KITCHEN GET /kitchen/tickets; has "kitchen sees it again" "$TK2KOT"
call $MANAGER POST /orders/$TK2/cancel '{"reason":"test"}'

echo "== network lock safety =="
expect "owner reads network info" 200 $OWNER GET /outlet/network
has "server reports whether it sees a real address" '"my_ip_ok"'
expect "private address refused as a rule" 400 $OWNER POST /outlet/network/rules '{"ip":"10.201.4.7","label":"x"}'
expect "192.168 address refused as a rule" 400 $OWNER POST /outlet/network/rules '{"ip":"192.168.1.10"}'
expect "lock cannot be turned on while the server only sees its own address" 409 $OWNER PUT /outlet/network/lock '{"enabled":true}'
expect "a public address is accepted as a rule" 204 $OWNER POST /outlet/network/rules '{"ip":"103.21.5.10","label":"Shop WiFi"}'
call $OWNER GET /outlet/network; has "rule is listed" "103.21.5.10"; RID=$(jget rules.0.id)
expect "rule can be removed" 204 $OWNER DELETE /outlet/network/rules/$RID

echo "== QR ordering (customer, no login) =="


cj() { echo "$JAR/$1"; }
G=$(cj g1); H=$(cj g2)
CODE=$(curl -s -o .oc_out -w "%{http_code}" "$B/api/qr/t/not-a-real-token-at-all-1234567890"); [ "$CODE" = "404" ] && ok "invalid QR token -> 404" || bad "invalid token got $CODE"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -c $G "$B/api/qr/t/$QRT"); [ "$CODE" = "200" ] && grep -q "Order Dosa" .oc_out && ok "guest sees the menu (view only)" || bad "menu not shown"
grep -q '"price":10000' .oc_out && ok "menu price is shown" || bad "no price"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -c $G -X POST "$B/api/qr/order" -H "$J" -d "{\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"); [ "$CODE" = "403" ] && ok "cannot order before joining (403)" || bad "order w/o session got $CODE"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -c $G -X POST "$B/api/qr/t/$QRT/join" -H "$J" -d '{"guest_name":"Asha"}'); [ "$CODE" = "200" ] && grep -q pending .oc_out && ok "first guest joins, waits for approval" || bad "join failed $CODE"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -c $G -X POST "$B/api/qr/order" -H "$J" -d "{\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"); [ "$CODE" = "403" ] && ok "cannot order before staff approve (403)" || bad "order before approve got $CODE"
call $CASHIER GET /notifications; has "staff were told a guest scanned" "qr.request"
call $CASHIER GET /qr/sessions; SESS=$(node -e "const s=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(s[0].id)")
CODE=$(curl -s -o .oc_out -w "%{http_code}" -c $H -X POST "$B/api/qr/t/$QRT/join" -H "$J" -d '{"pin":"0000"}'); [ "$CODE" = "409" ] && ok "second phone cannot join while pending" || bad "second phone got $CODE"
expect "waiter cannot approve? (waiter has qr.approve)" 204 $WAITER POST /qr/sessions/$SESS/approve
expect "kitchen cannot approve" 403 $KITCHEN POST /qr/sessions/$SESS/approve
curl -s -b $G "$B/api/qr/session" > .oc_out; PIN=$(jget table_pin); [ -n "$PIN" ] && ok "first guest sees the table PIN" || bad "no PIN for first guest"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -c $G -X POST "$B/api/qr/order" -H "$J" -d "{\"table_id\":\"$TB\",\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"); [ "$CODE" = "400" ] && ok "a table id in the request is refused (cannot pick another table)" || bad "table_id accepted ($CODE)"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -c $G -X POST "$B/api/qr/order" -H "$J" -d "{\"items\":[{\"item_id\":\"$I1\",\"qty\":99}]}"); [ "$CODE" = "400" ] && ok "qty over 10 refused" || bad "qty 99 got $CODE"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -c $G -X POST "$B/api/qr/order" -H "$J" -d "{\"items\":[{\"item_id\":\"$IW\",\"qty\":1,\"weight_g\":250}]}"); [ "$CODE" = "400" ] && grep -q "sold by weight" .oc_out && ok "a QR guest cannot order by weight (asked to call the staff)" || bad "weight item via QR got $CODE"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -c $G -X POST "$B/api/qr/order" -H "$J" -d "{\"items\":[{\"item_id\":\"$I1\",\"qty\":2},{\"item_id\":\"$I2\",\"qty\":1}]}"); [ "$CODE" = "201" ] && grep -q pending_approval .oc_out && ok "guest order waits for approval" || bad "qr order got $CODE"
call $KITCHEN GET /kitchen/tickets; hasnt "kitchen does NOT see it before approval" '"source":"qr"'
call $CASHIER GET "/kitchen/tickets?pending=1"; has "staff see the pending QR order" "Order Dosa"; PK=$(node -e "const t=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(t[0].id)")
expect "kitchen cannot approve QR orders" 403 $KITCHEN POST /kots/$PK/approve
expect "staff approve the QR order" 204 $CASHIER POST /kots/$PK/approve
call $KITCHEN GET /kitchen/tickets; has "kitchen now sees the QR order" "Order Dosa"
# friends join with the PIN
CODE=$(curl -s -o .oc_out -w "%{http_code}" -c $H -X POST "$B/api/qr/t/$QRT/join" -H "$J" -d '{"pin":"abcd"}'); [ "$CODE" = "403" ] && ok "wrong table PIN refused" || bad "wrong pin got $CODE"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -c $H -X POST "$B/api/qr/t/$QRT/join" -H "$J" -d "{\"pin\":\"$PIN\",\"guest_name\":\"Friend\"}"); [ "$CODE" = "200" ] && ok "friend joins with the PIN" || bad "friend join got $CODE"
curl -s -b $H "$B/api/qr/session" > .oc_out; has "friend sees the table's orders" "Order Dosa"; hasnt "friend does NOT get the table PIN" "table_pin"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -X POST "$B/api/qr/request-bill"); [ "$CODE" = "204" ] && ok "guest requests the bill" || bad "request bill got $CODE"
call $CASHIER GET /notifications; has "cashier sees the request" "bill.requested"
call $CASHIER GET /orders/active; QO=$(node -e "const o=JSON.parse(require('fs').readFileSync('.oc_out','utf8'));console.log(o.find(x=>x.label==='Table OT1').order_id)")
call $CASHIER POST /orders/$QO/bill '{}'; QB=$(jget bill.id); QT=$(jget bill.grand_total)
curl -s -b $G "$B/api/qr/session" > .oc_out; has "guest sees the bill" "invoice_no"; has "guest gets the restaurant UPI id" "democafe@okbank"
expect "cashier takes UPI payment" 200 $CASHIER POST /bills/$QB/pay "{\"payments\":[{\"method\":\"upi\",\"amount\":$QT}]}"
curl -s -b $G "$B/api/qr/session" > .oc_out; has "after payment the QR session is over" '"state":"none"'
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $G -X POST "$B/api/qr/order" -H "$J" -d "{\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"); [ "$CODE" = "403" ] && ok "old phone can no longer order (403)" || bad "old session still works ($CODE)"
CODE=$(curl -s -o .oc_out -w "%{http_code}" -b $H -X POST "$B/api/qr/order" -H "$J" -d "{\"items\":[{\"item_id\":\"$I1\",\"qty\":1}]}"); [ "$CODE" = "403" ] && ok "friend's phone also locked out (403)" || bad "friend session still works ($CODE)"
# regenerate the token: the old printed QR stops working
call $OWNER POST /tables/$TA/regenerate-qr; NEWTOK=$(jget qr_token)
CODE=$(curl -s -o /dev/null -w "%{http_code}" "$B/api/qr/t/$QRT"); [ "$CODE" = "404" ] && ok "regenerated QR: the old token is dead" || bad "old token still works ($CODE)"
CODE=$(curl -s -o /dev/null -w "%{http_code}" "$B/api/qr/t/$NEWTOK"); [ "$CODE" = "200" ] && ok "new token works" || bad "new token got $CODE"

echo "== live stream =="
call $CASHIER POST /stream/ticket; TK=$(jget ticket)
OUT=$(curl -s -N --max-time 2 "$B/api/stream?ticket=$TK" 2>/dev/null | head -c 100)
echo "$OUT" | grep -q connected && ok "stream connects with a ticket" || bad "stream did not connect ($OUT)"
CODE=$(curl -s -o /dev/null -w "%{http_code}" --max-time 2 "$B/api/stream?ticket=$TK"); [ "$CODE" = "401" ] && ok "a ticket works only once" || bad "ticket reuse got $CODE"
CODE=$(curl -s -o /dev/null -w "%{http_code}" --max-time 2 "$B/api/stream?ticket=garbage"); [ "$CODE" = "401" ] && ok "bad ticket refused" || bad "bad ticket got $CODE"
expect "mark notifications read" 204 $CASHIER POST /notifications/read '{"ids":[]}'

echo "== cleanup =="
call $CASHIER POST /shifts/close '{"closing_cash":0}'
rm -rf $JAR
echo
echo "passed=$pass failed=$fail"
[ $fail -eq 0 ]
