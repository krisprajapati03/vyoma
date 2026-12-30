#!/usr/bin/env bash
: "${SEED_PASSWORD:?set it to the password used with cmd/seed, or run scripts/run_all_checks.sh}"
# Checks sizes (variants) + add-ons, the role discount limit, loyalty points and the shared WhatsApp bill link.
# Needs the API running and `go run ./cmd/seed` done.   Usage: bash scripts/features_check.sh
B=${API:-http://localhost:8080}
pass=0; fail=0
J='Content-Type: application/json'
OUT=.fc_out

login() { curl -s -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\",\"app\":\"$3\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/'; }
OWNER=$(login owner@demo.local $SEED_PASSWORD admin); MANAGER=$(login manager@demo.local $SEED_PASSWORD admin)
CASHIER=$(login cashier@demo.local $SEED_PASSWORD pos); WAITER=$(login waiter@demo.local $SEED_PASSWORD pos)
OUTLET=$(curl -s $B/api/me -H "Authorization: Bearer $OWNER" | sed -E 's/.*"outlets":\[\{"id":"([^"]+)".*/\1/')

call() {
  local tok=$1 m=$2 p=$3 body=$4
  if [ -n "$body" ]; then CODE=$(curl -s -o $OUT -w "%{http_code}" -X $m "$B/api$p" -H "Authorization: Bearer $tok" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "$body")
  else CODE=$(curl -s -o $OUT -w "%{http_code}" -X $m "$B/api$p" -H "Authorization: Bearer $tok" -H "X-Outlet-ID: $OUTLET"); fi
}
ok()   { pass=$((pass+1)); echo "  ok    $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL  $1  -> $(head -c 220 $OUT)"; }
expect() { local label=$1 want=$2; shift 2; call "$@"; if [ "$CODE" = "$want" ]; then ok "$label ($CODE)"; else bad "$label: wanted $want got $CODE"; fi; }
has()  { if grep -q "$2" $OUT; then ok "$1"; else bad "$1 (missing $2)"; fi; }
jget() { node -e "let s=require('fs').readFileSync('$OUT','utf8');let o;try{o=JSON.parse(s)}catch(e){console.log('');process.exit()};let v=(function(p){return p.split('.').reduce((a,k)=>a==null?a:a[k],o)})(process.argv[1]);console.log(v==null?'':v)" "$1"; }
eq() { if [ "$2" = "$3" ]; then ok "$1 ($2)"; else bad "$1: wanted $3 got $2"; fi; }

echo "== menu with sizes and add-ons =="
call $OWNER POST /categories '{"name":"Feat Cat"}'; CAT=$(jget id)
call $OWNER POST /items "{\"category_id\":\"$CAT\",\"name\":\"Feat Pizza\",\"food_type\":\"veg\",\"price\":20000}"; PIZZA=$(jget id)
call $OWNER POST /items "{\"category_id\":\"$CAT\",\"name\":\"Feat Tea\",\"food_type\":\"veg\",\"price\":3000}"; TEA=$(jget id)
expect "group needs at least one option" 400 $OWNER POST /modifier-groups '{"name":"Bad","min_select":0,"max_select":1,"modifiers":[]}'
expect "min cannot exceed max" 400 $OWNER POST /modifier-groups '{"name":"Bad","min_select":3,"max_select":1,"modifiers":[{"name":"a","price":0}]}'
expect "cashier cannot make groups" 403 $CASHIER POST /modifier-groups '{"name":"X","min_select":0,"max_select":1,"modifiers":[{"name":"a","price":0}]}'
call $OWNER POST /modifier-groups '{"name":"Toppings","min_select":0,"max_select":2,"modifiers":[{"name":"Cheese","price":3000},{"name":"Olives","price":2000}]}'; G1=$(jget id)
call $OWNER POST /modifier-groups '{"name":"Spice","min_select":1,"max_select":1,"modifiers":[{"name":"Mild","price":0},{"name":"Hot","price":0}]}'; G2=$(jget id)
expect "sizes and groups saved on the item" 204 $OWNER PUT /items/$PIZZA/options "{\"variants\":[{\"name\":\"Half\",\"price\":12000},{\"name\":\"Full\",\"price\":20000}],\"group_ids\":[\"$G1\",\"$G2\"]}"
expect "same size name twice refused" 400 $OWNER PUT /items/$PIZZA/options "{\"variants\":[{\"name\":\"Half\",\"price\":1},{\"name\":\"half\",\"price\":2}],\"group_ids\":[]}"
call $OWNER GET /items/$PIZZA/options
node -e "const o=JSON.parse(require('fs').readFileSync('$OUT','utf8'));process.exit(o.variants.length===2&&o.group_ids.length===2?0:1)" && ok "item has 2 sizes and 2 groups" || bad "options not saved"
V_HALF=$(node -e "const o=JSON.parse(require('fs').readFileSync('$OUT','utf8'));console.log(o.variants.find(v=>v.name==='Half').id)")
V_FULL=$(node -e "const o=JSON.parse(require('fs').readFileSync('$OUT','utf8'));console.log(o.variants.find(v=>v.name==='Full').id)")
call $OWNER GET /modifier-groups
M_CHEESE=$(node -e "const g=JSON.parse(require('fs').readFileSync('$OUT','utf8')).find(x=>x.name==='Toppings');console.log(g.modifiers.find(m=>m.name==='Cheese').id)")
M_OLIVE=$(node -e "const g=JSON.parse(require('fs').readFileSync('$OUT','utf8')).find(x=>x.name==='Toppings');console.log(g.modifiers.find(m=>m.name==='Olives').id)")
M_MILD=$(node -e "const g=JSON.parse(require('fs').readFileSync('$OUT','utf8')).find(x=>x.name==='Spice');console.log(g.modifiers.find(m=>m.name==='Mild').id)")
expect "POS menu loads" 200 $CASHIER GET /menu
node -e "const m=JSON.parse(require('fs').readFileSync('$OUT','utf8'));const p=m.items.find(i=>i.name==='Feat Pizza');process.exit(p.variants.length===2&&p.group_ids.length===2&&m.modifier_groups.length>=2?0:1)" && ok "menu carries sizes, group ids and the groups" || bad "menu is missing options"

call $OWNER POST /tables/bulk '{"prefix":"FT","count":3,"seats":4}'
call $OWNER GET /tables
TABLES=$(node -e "const t=JSON.parse(require('fs').readFileSync('$OUT','utf8')).filter(a=>a.name.startsWith('FT'));console.log(t.map(x=>x.id).join(' '))")
TA=$(echo $TABLES | cut -d' ' -f1); TB=$(echo $TABLES | cut -d' ' -f2); TC=$(echo $TABLES | cut -d' ' -f3)

echo "== ordering with sizes and add-ons =="
expect "pizza without a size refused" 400 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$PIZZA\",\"qty\":1}]}"
has "message asks for a size" "choose a size"
expect "required add-on group missing refused" 400 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$PIZZA\",\"qty\":1,\"variant_id\":\"$V_HALF\"}]}"
has "message names the group" "Spice"
expect "tea does not accept a size" 400 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$TEA\",\"qty\":1,\"variant_id\":\"$V_HALF\"}]}"
expect "tea does not accept a pizza add-on" 400 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$TEA\",\"qty\":1,\"modifier_ids\":[\"$M_CHEESE\"]}]}"
expect "the same add-on twice refused" 400 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$PIZZA\",\"qty\":1,\"variant_id\":\"$V_HALF\",\"modifier_ids\":[\"$M_MILD\",\"$M_CHEESE\",\"$M_CHEESE\"]}]}"
expect "Half pizza + cheese + olives + mild x2" 201 $WAITER POST /orders/send "{\"table_id\":\"$TA\",\"items\":[{\"item_id\":\"$PIZZA\",\"qty\":2,\"variant_id\":\"$V_HALF\",\"modifier_ids\":[\"$M_CHEESE\",\"$M_OLIVE\",\"$M_MILD\"]},{\"item_id\":\"$TEA\",\"qty\":1}]}"
ORDER_A=$(jget id)
eq "subtotal = 2 x (120+30+20) + 30 tea = 370.00" "$(jget subtotal)" 37000
has "order shows the size" '"variant_name":"Half"'
has "order shows an add-on" '"name":"Cheese"'
call $OWNER GET /items/$PIZZA/options; call $OWNER PUT /items/$PIZZA/options "{\"variants\":[{\"id\":\"$V_HALF\",\"name\":\"Half\",\"price\":99900},{\"id\":\"$V_FULL\",\"name\":\"Full\",\"price\":20000}],\"group_ids\":[\"$G1\",\"$G2\"]}"
call $CASHIER GET /orders/$ORDER_A
eq "old order keeps its own price after the owner re-prices the size" "$(jget subtotal)" 37000
expect "owner restores the Half price" 204 $OWNER PUT /items/$PIZZA/options "{\"variants\":[{\"id\":\"$V_HALF\",\"name\":\"Half\",\"price\":12000},{\"id\":\"$V_FULL\",\"name\":\"Full\",\"price\":20000}],\"group_ids\":[\"$G1\",\"$G2\"]}"

echo "== discount limit by role =="
call $OWNER GET /outlet
BODY=$(node -e "const o=JSON.parse(require('fs').readFileSync('$OUT','utf8'));o.cashier_max_discount_bp=1000;o.manager_max_discount_bp=2000;console.log(JSON.stringify(o))")
expect "owner sets cashier 10% / manager 20%" 204 $OWNER PUT /outlet "$BODY"
expect "limit above 100% refused" 400 $OWNER PUT /outlet "$(echo $BODY | sed 's/"cashier_max_discount_bp":1000/"cashier_max_discount_bp":10001/')"
expect "cashier 15% discount refused" 403 $CASHIER POST /orders/$ORDER_A/bill '{"discount_type":"percent","discount_value":1500}'
has "message states the limit" "at most 10"
expect "cashier flat discount above 10% refused" 403 $CASHIER POST /orders/$ORDER_A/bill '{"discount_type":"flat","discount_value":4000}'
expect "cashier 10% discount allowed" 200 $CASHIER POST /orders/$ORDER_A/bill '{"discount_type":"percent","discount_value":1000}'
eq "discount limit is told to the screen" "$(jget discount_limit_bp)" 1000
call $CASHIER POST /orders/$ORDER_A/bill '{}'
BILL_A=$(jget bill.id); TOTAL_A=$(jget bill.grand_total)

echo "== loyalty points =="
expect "waiter has no access to customers" 403 $WAITER GET "/customers/lookup?phone=9876500001"
expect "bad mobile number refused" 400 $CASHIER GET "/customers/lookup?phone=12345"
expect "points rules start off" 200 $CASHIER GET /loyalty/settings
has "loyalty is off by default" '"enabled":false'
expect "cashier cannot change the rules" 403 $CASHIER PUT /loyalty/settings '{"enabled":true,"earn_per_100":5,"point_value":100,"min_redeem":10,"max_redeem_bp":5000}'
expect "owner turns points on (5 per 100, 1 pt = 1 rupee, min 10, max 50%)" 204 $OWNER PUT /loyalty/settings '{"enabled":true,"earn_per_100":5,"point_value":100,"min_redeem":10,"max_redeem_bp":5000}'
expect "new customer is not found yet" 200 $CASHIER GET "/customers/lookup?phone=+91%2098765%2000001"
has "lookup says not found" '"found":false'
expect "cashier adds the customer to the order" 200 $CASHIER POST /orders/$ORDER_A/customer '{"phone":"98765 00001","name":"Ravi"}'
eq "points start at zero" "$(jget customer.points)" 0
call $CASHIER POST /orders/$ORDER_A/bill '{"redeem_points":10}'
eq "cannot redeem points the customer does not have" "$CODE" 400
call $CASHIER POST /orders/$ORDER_A/bill '{}'
BILL_A=$(jget bill.id); TOTAL_A=$(jget bill.grand_total)
expect "cashier opens a shift" 201 $CASHIER POST /shifts/open '{"opening_cash":10000}' 2>/dev/null || true
expect "pay bill A in cash" 200 $CASHIER POST /bills/$BILL_A/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$TOTAL_A}]}"
EXPECT_PTS=$(( TOTAL_A * 5 / 10000 ))
call $CASHIER GET "/customers/lookup?phone=9876500001"
eq "customer earned floor(total x 5 / 100 rupees) points" "$(jget customer.points)" $EXPECT_PTS
eq "one visit counted" "$(jget customer.visits)" 1
CUST=$(jget customer.id)
call $CASHIER GET /bills/$BILL_A; has "receipt shows the points earned" '"points_earned":'$EXPECT_PTS

echo "   (second visit: use the points)"
expect "Full pizza + hot... (Mild) x3" 201 $WAITER POST /orders/send "{\"table_id\":\"$TB\",\"items\":[{\"item_id\":\"$PIZZA\",\"qty\":3,\"variant_id\":\"$V_FULL\",\"modifier_ids\":[\"$M_MILD\"]}]}"
ORDER_B=$(jget id)
expect "same customer added by the same number" 200 $CASHIER POST /orders/$ORDER_B/customer '{"phone":"9876500001"}'
eq "it is the same customer" "$(jget customer.id)" "$CUST"
call $CASHIER POST /orders/$ORDER_B/bill "{\"redeem_points\":$((EXPECT_PTS + 1))}"
eq "more points than the customer has refused" "$CODE" 400
if [ "$EXPECT_PTS" -lt 10 ]; then
  echo "   (customer has under 10 points; giving points by hand to test redeeming)"
  expect "manager corrects points (+100, reason)" 204 $MANAGER POST /customers/$CUST/adjust '{"points":100,"note":"test welcome gift"}'
  expect "cashier cannot correct points" 403 $CASHIER POST /customers/$CUST/adjust '{"points":5,"note":"x"}'
  EXPECT_PTS=$((EXPECT_PTS + 100))
fi
call $CASHIER POST /orders/$ORDER_B/bill '{"redeem_points":5}'
eq "below the minimum refused" "$CODE" 400
call $CASHIER POST /orders/$ORDER_B/bill '{"redeem_points":10}'
eq "redeem 10 points accepted" "$CODE" 200
BILL_B=$(jget bill.id); TOTAL_B=$(jget bill.grand_total)
eq "bill shows 10 points" "$(jget bill.loyalty_points)" 10
eq "worth Rs 10.00" "$(jget bill.loyalty_amount)" 1000
call $CASHIER POST /orders/$ORDER_B/bill '{}'
TOTAL_NO_PTS=$(jget bill.grand_total)
call $CASHIER POST /orders/$ORDER_B/bill '{"redeem_points":10}'
BILL_B=$(jget bill.id); TOTAL_B=$(jget bill.grand_total)
if [ "$TOTAL_B" -lt "$TOTAL_NO_PTS" ]; then ok "points lower the total ($TOTAL_NO_PTS -> $TOTAL_B)"; else bad "points did not lower the total"; fi
expect "wrong amount refused" 400 $CASHIER POST /bills/$BILL_B/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$TOTAL_NO_PTS}]}"
expect "pay bill B" 200 $CASHIER POST /bills/$BILL_B/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$TOTAL_B}]}"
EARNED_B=$(( TOTAL_B * 5 / 10000 ))
call $CASHIER GET "/customers/lookup?phone=9876500001"
eq "balance = before - 10 + earned" "$(jget customer.points)" $(( EXPECT_PTS - 10 + EARNED_B ))
expect "ledger lists earn, redeem and correction lines" 200 $OWNER GET /customers/$CUST/ledger
has "ledger has a redeem line" '"kind":"redeem"'
has "ledger has an earn line" '"kind":"earn"'
expect "customer book lists the customer" 200 $MANAGER GET "/customers?q=9876500001"
has "book shows the name" "Ravi"

echo "== bill link for WhatsApp =="
expect "cashier makes the link" 200 $CASHIER POST /bills/$BILL_B/share
PATH_B=$(jget path)
case "$PATH_B" in /api/public/bill/*) ok "link looks right";; *) bad "link is $PATH_B";; esac
CODE=$(curl -s -o $OUT -w "%{http_code}" "$B$PATH_B"); eq "anyone with the link can open it (no login)" "$CODE" 200
has "page shows the bill number" "TAX INVOICE\|BILL OF SUPPLY"
has "page shows the size" "Full"
has "page shows the loyalty line" "Loyalty points"
CODE=$(curl -s -o $OUT -w "%{http_code}" "$B/api/public/bill/aaaaaaaaaaaaaaaaaaaaaaaaaaaa"); eq "a wrong link gives 404" "$CODE" 404
expect "waiter cannot make bill links" 403 $WAITER POST /bills/$BILL_B/share


echo "== item photos for the QR menu =="
JPG=$(node -e "process.stdout.write(Buffer.concat([Buffer.from([0xff,0xd8,0xff,0xe0]),Buffer.alloc(300,7)]).toString('base64'))")
TXT=$(node -e "process.stdout.write(Buffer.from('this is not a picture, just plain text '.repeat(10)).toString('base64'))")
node -e "process.stdout.write(JSON.stringify({data:Buffer.concat([Buffer.from([0xff,0xd8,0xff,0xe0]),Buffer.alloc(610*1024,7)]).toString('base64')}))" > .fc_big
expect "cashier cannot upload a photo" 403 $CASHIER PUT /items/$TEA/image "{\"data\":\"$JPG\"}"
expect "plain text refused as a photo" 400 $OWNER PUT /items/$TEA/image "{\"data\":\"$TXT\"}"
has "message names the formats" "JPG, PNG or WebP"
CODE=$(curl -s -o $OUT -w "%{http_code}" -X PUT "$B/api/items/$TEA/image" -H "Authorization: Bearer $OWNER" -H "X-Outlet-ID: $OUTLET" -H "$J" -d @.fc_big); rm -f .fc_big; eq "photo above 600 KB refused" "$CODE" 400
expect "owner saves a photo" 204 $OWNER PUT /items/$TEA/image "{\"data\":\"$JPG\"}"
call $OWNER GET /items; IMGURL=$(node -e "const a=JSON.parse(require('fs').readFileSync('$OUT','utf8'));console.log(a.find(i=>i.name==='Feat Tea').image)")
case "$IMGURL" in /api/public/items/*/image\?v=*) ok "item list carries the photo link";; *) bad "photo link is '$IMGURL'";; esac
CODE=$(curl -s -o $OUT -D .fc_hdr -w "%{http_code}" "$B$IMGURL"); eq "anyone can open the photo (no login)" "$CODE" 200
grep -qi "content-type: image/jpeg" .fc_hdr && ok "served as image/jpeg" || bad "wrong content type"
grep -qi "cache-control: public" .fc_hdr && ok "cached for a year (link changes with the photo)" || bad "no cache header"
rm -f .fc_hdr
call $OWNER GET /items; node -e "const a=JSON.parse(require('fs').readFileSync('$OUT','utf8'));process.exit(a.find(i=>i.name==='Feat Pizza').image===''?0:1)" && ok "an item without a photo has an empty link" || bad "pizza should have no photo"
expect "owner removes the photo" 204 $OWNER DELETE /items/$TEA/image
CODE=$(curl -s -o $OUT -w "%{http_code}" "$B$IMGURL"); eq "removed photo gives 404" "$CODE" 404
CODE=$(curl -s -o $OUT -w "%{http_code}" "$B/api/public/items/999999999/image"); eq "unknown item photo gives 404" "$CODE" 404
echo; echo "passed=$pass failed=$fail"
rm -f $OUT
[ $fail -eq 0 ]
