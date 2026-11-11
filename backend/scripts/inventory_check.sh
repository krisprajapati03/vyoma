#!/usr/bin/env bash
# Local smoke test for the inventory module. Needs the API running and `go run ./cmd/seed` done.
# Usage: API=http://localhost:8081 bash scripts/inventory_check.sh
# Auto-deduction (hooks.AfterPaid) is verified by a Go integration test; set DATABASE_URL to run it from here.
B=${API:-http://localhost:8081}
pass=0; fail=0
J='Content-Type: application/json'
OUT=$(mktemp)

login() { curl -s -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\",\"app\":\"$3\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/'; }
OWNER=$(login owner@demo.local Owner@12345 admin)
MANAGER=$(login manager@demo.local Manager@12345 admin)
CASHIER=$(login cashier@demo.local Cashier@12345 pos)
WAITER=$(login waiter@demo.local Waiter@12345 pos)
OUTLET=$(curl -s $B/api/me -H "Authorization: Bearer $OWNER" | sed -E 's/.*"outlets":\[\{"id":"([^"]+)".*/\1/')
S="$RANDOM$RANDOM"

expect() { # label want token method path [body]
  local label=$1 want=$2 tok=$3 method=$4 path=$5 body=$6 got
  if [ -n "$body" ]; then
    got=$(curl -s -o $OUT -w "%{http_code}" -X "$method" "$B/api$path" -H "Authorization: Bearer $tok" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "$body")
  else
    got=$(curl -s -o $OUT -w "%{http_code}" -X "$method" "$B/api$path" -H "Authorization: Bearer $tok" -H "X-Outlet-ID: $OUTLET")
  fi
  if [ "$got" = "$want" ]; then pass=$((pass+1)); echo "  ok    $label ($got)"; else fail=$((fail+1)); echo "  FAIL  $label: wanted $want got $got -> $(head -c 200 $OUT)"; fi
}
field() { sed -E "s/.*\"$1\":\"([^\"]+)\".*/\1/" $OUT; }
numfield() { grep -o "\"$1\":-\?[0-9.]*" $OUT | head -1 | cut -d: -f2; }
check() { if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "  ok    $1 ($3)"; else fail=$((fail+1)); echo "  FAIL  $1: wanted $2 got $3"; fi; }

echo "== permission: cashier and waiter are refused =="
for who in CASHIER WAITER; do
  expect "$who GET materials" 403 "${!who}" GET /stock/materials
  expect "$who POST materials" 403 "${!who}" POST /stock/materials '{"name":"x","unit":"kg"}'
  expect "$who GET purchases" 403 "${!who}" GET /stock/purchases
  expect "$who GET recipes" 403 "${!who}" GET /stock/recipes
  expect "$who GET movements" 403 "${!who}" GET /stock/movements
done

echo "== owner and manager are allowed =="
expect "owner list materials" 200 "$OWNER" GET /stock/materials
expect "manager list materials" 200 "$MANAGER" GET /stock/materials
expect "manager units" 200 "$MANAGER" GET /stock/units
expect "manager low stock" 200 "$MANAGER" GET /stock/low
expect "manager valuation" 200 "$MANAGER" GET /stock/valuation

echo "== materials: validation =="
expect "empty name" 400 "$OWNER" POST /stock/materials '{"name":"","unit":"kg"}'
expect "bad unit" 400 "$OWNER" POST /stock/materials '{"name":"Bad","unit":"box"}'
expect "negative min stock" 400 "$OWNER" POST /stock/materials '{"name":"Bad","unit":"kg","min_stock":-1}'
expect "display unit of other family" 400 "$OWNER" POST /stock/materials '{"name":"Bad","unit":"kg","display_unit":"ml"}'
expect "unknown field" 400 "$OWNER" POST /stock/materials '{"name":"Bad","unit":"kg","hack":1}'
expect "bad id" 400 "$OWNER" PUT /stock/materials/not-a-uuid '{"name":"x","unit":"kg"}'

echo "== materials: create, search, duplicate =="
expect "create flour" 201 "$OWNER" POST /stock/materials "{\"name\":\"Flour $S\",\"unit\":\"kg\",\"display_unit\":\"g\",\"min_stock\":5,\"cost_per_unit\":5000,\"opening_stock\":2}"
FLOUR=$(field id)
expect "create oil" 201 "$OWNER" POST /stock/materials "{\"name\":\"Oil $S\",\"unit\":\"l\",\"min_stock\":1,\"cost_per_unit\":12000}"
OIL=$(field id)
expect "duplicate name" 409 "$OWNER" POST /stock/materials "{\"name\":\"flour $S\",\"unit\":\"kg\"}"
expect "search" 200 "$OWNER" GET "/stock/materials?q=Flour%20$S"
check "search finds flour" 1 "$(grep -o "\"id\":\"$FLOUR\"" $OUT | wc -l | tr -d ' ')"
expect "low filter" 200 "$OWNER" GET "/stock/materials?low=1"
check "flour is low (2 <= 5)" 1 "$(grep -o "\"id\":\"$FLOUR\"" $OUT | wc -l | tr -d ' ')"
expect "update flour" 204 "$OWNER" PUT /stock/materials/$FLOUR "{\"name\":\"Flour $S\",\"unit\":\"kg\",\"display_unit\":\"g\",\"min_stock\":1,\"cost_per_unit\":5000}"
expect "update unknown" 404 "$OWNER" PUT /stock/materials/00000000-0000-0000-0000-000000000000 '{"name":"x","unit":"kg"}'

echo "== suppliers =="
expect "supplier needs name" 400 "$OWNER" POST /stock/suppliers '{"name":""}'
expect "supplier bad gstin" 400 "$OWNER" POST /stock/suppliers '{"name":"A","gstin":"123"}'
expect "create supplier" 201 "$MANAGER" POST /stock/suppliers "{\"name\":\"Sup $S\",\"phone\":\"9999999999\",\"gstin\":\"29ABCDE1234F1Z5\"}"
SUP=$(field id)
expect "update supplier" 204 "$OWNER" PUT /stock/suppliers/$SUP "{\"name\":\"Sup $S\",\"notes\":\"weekly\"}"
expect "list suppliers" 200 "$OWNER" GET /stock/suppliers

echo "== purchase adds stock + weighted average cost =="
expect "purchase without lines" 400 "$OWNER" POST /stock/purchases '{"lines":[]}'
expect "purchase zero qty" 400 "$OWNER" POST /stock/purchases "{\"lines\":[{\"material_id\":\"$FLOUR\",\"quantity\":0,\"unit_cost\":100}]}"
expect "purchase bad status" 400 "$OWNER" POST /stock/purchases "{\"payment_status\":\"later\",\"lines\":[{\"material_id\":\"$FLOUR\",\"quantity\":1,\"unit_cost\":100}]}"
expect "purchase unknown material" 400 "$OWNER" POST /stock/purchases '{"lines":[{"material_id":"00000000-0000-0000-0000-000000000000","quantity":1,"unit_cost":100}]}'
# flour: 2 kg @ 50.00 + 8 kg @ 60.00 -> 10 kg, average 58.00 = 5800 paise
expect "create purchase" 201 "$OWNER" POST /stock/purchases "{\"supplier_id\":\"$SUP\",\"invoice_no\":\"INV-$S\",\"payment_status\":\"unpaid\",\"lines\":[{\"material_id\":\"$FLOUR\",\"quantity\":8,\"unit_cost\":6000},{\"material_id\":\"$OIL\",\"quantity\":5,\"unit_cost\":13000}]}"
PUR=$(field id)
check "purchase total" 113000 "$(numfield total)"
expect "get flour" 200 "$OWNER" GET "/stock/materials?q=Flour%20$S"
check "flour stock 10" 10 "$(numfield current_stock)"
check "flour avg cost 5800" 5800 "$(numfield cost_per_unit)"
expect "purchase detail" 200 "$OWNER" GET /stock/purchases/$PUR
check "detail has 2 lines" 2 "$(grep -o '"material_id"' $OUT | wc -l | tr -d ' ')"
expect "purchase list" 200 "$OWNER" GET /stock/purchases
expect "purchase list bad date" 400 "$OWNER" GET "/stock/purchases?from=yesterday"

echo "== wastage and adjustment =="
expect "wastage needs reason" 400 "$OWNER" POST /stock/materials/$FLOUR/wastage '{"quantity":1}'
expect "wastage zero" 400 "$OWNER" POST /stock/materials/$FLOUR/wastage '{"quantity":0,"reason":"spoiled"}'
expect "wastage 1.5" 200 "$OWNER" POST /stock/materials/$FLOUR/wastage '{"quantity":1.5,"reason":"spoiled"}'
expect "flour after wastage" 200 "$OWNER" GET "/stock/materials?q=Flour%20$S"
check "flour stock 8.5" 8.5 "$(numfield current_stock)"
expect "adjust negative" 400 "$OWNER" POST /stock/materials/$FLOUR/adjust '{"counted":-1}'
expect "adjust missing counted" 400 "$OWNER" POST /stock/materials/$FLOUR/adjust '{"reason":"x"}'
expect "adjust to 7" 200 "$OWNER" POST /stock/materials/$FLOUR/adjust '{"counted":7,"reason":"monthly count"}'
check "adjust difference -1.5" -1.5 "$(numfield difference)"
expect "movements of flour" 200 "$OWNER" GET "/stock/movements?material_id=$FLOUR"
for t in opening purchase wastage adjustment; do check "ledger has $t" 1 "$(grep -o "\"type\":\"$t\"" $OUT | wc -l | tr -d ' ')"; done
expect "movements filter type" 200 "$OWNER" GET "/stock/movements?type=wastage&from=2020-01-01"
expect "movements bad type" 400 "$OWNER" GET "/stock/movements?type=theft"
expect "valuation" 200 "$OWNER" GET /stock/valuation

echo "== cancel purchase reverses stock =="
expect "cancel purchase" 204 "$OWNER" POST /stock/purchases/$PUR/cancel
expect "cancel again" 409 "$OWNER" POST /stock/purchases/$PUR/cancel
expect "oil after cancel" 200 "$OWNER" GET "/stock/materials?q=Oil%20$S"
check "oil stock back to 0" 0 "$(numfield current_stock)"
expect "flour after cancel" 200 "$OWNER" GET "/stock/materials?q=Flour%20$S"
check "flour stock 7-8=-1" -1 "$(numfield current_stock)"

echo "== recipes =="
expect "create category" 201 "$OWNER" POST /categories "{\"name\":\"InvCat $S\"}"
CAT=$(field id)
expect "create item" 201 "$OWNER" POST /items "{\"category_id\":\"$CAT\",\"name\":\"Roti $S\",\"food_type\":\"veg\",\"price\":2000}"
ITEM=$(field id)
expect "recipe unknown item" 404 "$OWNER" PUT /stock/recipes/00000000-0000-0000-0000-000000000000 '{"lines":[]}'
expect "recipe zero qty" 400 "$OWNER" PUT /stock/recipes/$ITEM "{\"lines\":[{\"material_id\":\"$FLOUR\",\"quantity\":0}]}"
expect "recipe duplicate material" 400 "$OWNER" PUT /stock/recipes/$ITEM "{\"lines\":[{\"material_id\":\"$FLOUR\",\"quantity\":0.1},{\"material_id\":\"$FLOUR\",\"quantity\":0.2}]}"
expect "recipe unknown material" 400 "$OWNER" PUT /stock/recipes/$ITEM '{"lines":[{"material_id":"00000000-0000-0000-0000-000000000000","quantity":0.1}]}'
expect "set recipe" 204 "$OWNER" PUT /stock/recipes/$ITEM "{\"lines\":[{\"material_id\":\"$FLOUR\",\"quantity\":0.05},{\"material_id\":\"$OIL\",\"quantity\":0.01}]}"
expect "get recipe" 200 "$OWNER" GET /stock/recipes/$ITEM
# flour 0.05 * 5800 = 290 ; oil 0.01 * 13000 = 130 -> 420
check "food cost per portion 420" 420 "$(numfield cost)"
expect "recipe list" 200 "$MANAGER" GET /stock/recipes
check "recipe list shows item" 1 "$(grep -o "\"item_id\":\"$ITEM\"" $OUT | wc -l | tr -d ' ')"

echo "== auto deduction through hooks.AfterPaid (Go integration test) =="
if [ -n "$DATABASE_URL" ]; then
  if (cd "$(dirname "$0")/.." && go test ./internal/inventory -run TestDeductForOrder -count=1 >/dev/null 2>&1); then pass=$((pass+1)); echo "  ok    DeductForOrder test (idempotent, voids skipped, negative allowed)"; else fail=$((fail+1)); echo "  FAIL  DeductForOrder go test"; fi
else
  echo "  skip  set DATABASE_URL to run: go test ./internal/inventory -run TestDeductForOrder"
fi

echo "== cleanup =="
expect "remove recipe" 204 "$OWNER" PUT /stock/recipes/$ITEM '{"lines":[]}'
expect "delete flour" 204 "$OWNER" DELETE /stock/materials/$FLOUR
expect "delete oil" 204 "$OWNER" DELETE /stock/materials/$OIL
expect "deleted flour is gone" 404 "$OWNER" POST /stock/materials/$FLOUR/wastage '{"quantity":1,"reason":"x"}'
expect "delete supplier" 204 "$OWNER" DELETE /stock/suppliers/$SUP
expect "delete item" 204 "$OWNER" DELETE /items/$ITEM

echo; echo "passed: $pass   failed: $fail"
[ "$fail" -eq 0 ]
