#!/usr/bin/env bash
: "${SEED_PASSWORD:?set it to the password used with cmd/seed, or run scripts/run_all_checks.sh}"
# API check for the REPORTS module. Needs: API running on $API (default :8083) against a database that has the seed
# and the fixtures:  docker exec -i pos_postgres psql -U pos -d pos_reports -v ON_ERROR_STOP=1 < scripts/reports_fixtures.sql
# Usage: bash scripts/reports_check.sh        (needs node for reading JSON)
B=${API:-http://localhost:8083}
TMP=${TMPDIR:-/tmp}/reports_check.$$; mkdir -p "$TMP"; OUT=$TMP/out; HDR=$TMP/hdr
trap 'rm -rf "$TMP"' EXIT
pass=0; fail=0
J='Content-Type: application/json'

login() { curl -s -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\",\"app\":\"$3\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/'; }
OWNER=$(login owner@demo.local $SEED_PASSWORD admin)
MANAGER=$(login manager@demo.local $SEED_PASSWORD admin)
CASHIER=$(login cashier@demo.local $SEED_PASSWORD pos)
WAITER=$(login waiter@demo.local $SEED_PASSWORD pos)
KITCHEN=$(login kitchen@demo.local $SEED_PASSWORD pos)
OUTLET=$(curl -s $B/api/me -H "Authorization: Bearer $OWNER" | sed -E 's/.*"outlets":\[\{"id":"([^"]+)".*/\1/')

ok()  { pass=$((pass+1)); echo "  ok    $1"; }
bad() { fail=$((fail+1)); echo "  FAIL  $1"; }

# get <token> <path>  -> body in $OUT, status in $CODE, headers in $HDR
get() { CODE=$(curl -s -o "$OUT" -D "$HDR" -w "%{http_code}" "$B/api$2" -H "Authorization: Bearer $1" -H "X-Outlet-ID: $OUTLET"); }
status() { # label want token path
  get "$3" "$4"
  if [ "$CODE" = "$2" ]; then ok "$1 ($CODE)"; else bad "$1: wanted $2 got $CODE -> $(head -c 160 "$OUT")"; fi
}
# val <js expression over d>  (d = parsed JSON of the last response)
val() { node -e "let s='';process.stdin.on('data',c=>s+=c).on('end',()=>{const d=JSON.parse(s);console.log(String(eval(process.argv[1])))})" "$1" < "$OUT" 2>&1; }
want() { # label expr expected
  local got; got=$(val "$2")
  if [ "$got" = "$3" ]; then ok "$1 = $3"; else bad "$1: wanted $3 got $got"; fi
}
has() { if grep -q -- "$2" "$1"; then ok "$3"; else bad "$3 (missing $2)"; fi; }

R="from=2026-10-01&to=2026-10-03"
PATHS="today summary items payments register gst hourly staff shifts discounts profit"

echo "== RBAC: only owner and manager (report.view) =="
for p in $PATHS; do
  status "cashier  /reports/$p" 403 "$CASHIER" "/reports/$p?$R"
  status "waiter   /reports/$p" 403 "$WAITER"  "/reports/$p?$R"
  status "kitchen  /reports/$p" 403 "$KITCHEN" "/reports/$p?$R"
  status "manager  /reports/$p" 200 "$MANAGER" "/reports/$p?$R"
  status "owner    /reports/$p" 200 "$OWNER"   "/reports/$p?$R"
done
CODE=$(curl -s -o /dev/null -w "%{http_code}" "$B/api/reports/summary?$R" -H "X-Outlet-ID: $OUTLET")
if [ "$CODE" = 401 ]; then ok "no token is refused (401)"; else bad "no token wanted 401 got $CODE"; fi
CODE=$(curl -s -o /dev/null -w "%{http_code}" "$B/api/reports/summary?$R" -H "Authorization: Bearer $OWNER" -H "X-Outlet-ID: 999999999")
case "$CODE" in 400|403|404) ok "foreign outlet id is refused ($CODE)";; *) bad "foreign outlet wanted 4xx got $CODE";; esac

echo "== sales summary 2026-10-01..03 (7 paid bills; unpaid and void bills excluded) =="
get "$OWNER" "/reports/summary?$R"
want "days returned" "d.days.length" 3
want "bills" "d.totals.bills" 7
want "subtotal" "d.totals.subtotal" 485000
want "discount" "d.totals.discount" 13500
want "service charge" "d.totals.service_charge" 10000
want "taxable" "d.totals.taxable" 441500
want "cgst" "d.totals.cgst" 11112
want "sgst" "d.totals.sgst" 11113
want "non-gst" "d.totals.non_gst" 40000
want "round-off" "d.totals.round_off" 75
want "total" "d.totals.total" 503800
want "average bill" "d.average_bill" 71971
want "taxable+tax+nongst+roundoff = total" "d.totals.taxable+d.totals.cgst+d.totals.sgst+d.totals.non_gst+d.totals.round_off" 503800
want "previous period range" "d.previous.from+'..'+d.previous.to" "2026-09-28..2026-09-30"
want "previous total" "d.previous.total" 26300
want "change pct vs previous" "d.previous.total_change_pct" 1815.59

echo "== IST day boundaries (bill at 00:10 IST on 10-02 is still 10-01 in UTC) =="
get "$OWNER" "/reports/summary?from=2026-10-01&to=2026-10-01"
want "10-01 bills" "d.totals.bills" 3
want "10-01 total" "d.totals.total" 180100
get "$OWNER" "/reports/summary?from=2026-10-02&to=2026-10-02"
want "10-02 bills" "d.totals.bills" 2
want "10-02 total" "d.totals.total" 133200
get "$OWNER" "/reports/summary?$R"
want "per-day 10-03" "d.days[2].date+':'+d.days[2].total" "2026-10-03:190500"
get "$OWNER" "/reports/summary?from=2026-10-04&to=2026-10-05"
want "quiet days are zero rows" "d.days.length+':'+d.totals.total" "2:0"
want "falling to zero vs previous = -100" "d.previous.total_change_pct" "-100"
get "$OWNER" "/reports/summary?from=2026-01-10&to=2026-01-11"
want "no previous data -> null pct" "d.previous.total_change_pct" "null"

echo "== item-wise: voided lines excluded =="
get "$OWNER" "/reports/items?$R"
FI="d.items.find(x=>x.item=='FX Cold Coffee')"
want "items" "d.items.length" 4
want "top item" "d.items[0].item+':'+d.items[0].qty+':'+d.items[0].amount" "FX Paneer Tikka:10:250000"
want "dal makhani" "(x=>x.qty+':'+x.amount)(d.items.find(x=>x.item=='FX Dal Makhani'))" "5:150000"
want "cold coffee excludes the voided one" "($FI).qty+':'+($FI).amount" "3:45000"
want "cold coffee voided shown apart" "($FI).void_qty+':'+($FI).void_amount" "1:15000"
want "share of paneer" "d.items[0].share_pct" 51.55
want "total amount = subtotal of bills" "d.totals.amount" 485000
want "total void" "d.totals.void_qty+':'+d.totals.void_amount" "1:15000"
want "category rollup" "d.categories.map(c=>c.category+'='+c.amount).join(',')" "FX Starters=250000,FX Mains=150000,FX Beverages=85000"

echo "== payment modes (split aware) =="
get "$OWNER" "/reports/payments?$R"
want "cash" "d.modes[0].method+':'+d.modes[0].amount+':'+d.modes[0].count" "cash:214800:4"
want "upi" "d.modes[1].method+':'+d.modes[1].amount+':'+d.modes[1].count" "upi:143200:3"
want "card" "d.modes[2].method+':'+d.modes[2].amount+':'+d.modes[2].count" "card:145800:2"
want "other" "d.modes[3].method+':'+d.modes[3].amount" "other:0"
want "total equals sales" "d.total" 503800
want "bills and split bills" "d.bills+':'+d.split_bills" "7:2"

echo "== GST summary + invoice register =="
get "$OWNER" "/reports/gst?$R"
LINE="r=>r.rate_bp+':'+r.bills+':'+r.taxable+':'+r.cgst+':'+r.sgst+':'+r.total_tax"
want "5% line" "($LINE)(d.rates.find(x=>x.rate_bp==500))" "500:5:336500:8412:8413:16825"
want "18% line" "($LINE)(d.rates.find(x=>x.rate_bp==1800))" "1800:1:30000:2700:2700:5400"
want "composition line is separate" "d.bill_of_supply.bills+':'+d.bill_of_supply.amount" "1:75000"
want "bill of supply not in tax rates" "d.rates.some(x=>x.rate_bp==0)" false
want "non-gst line" "d.non_gst.bills+':'+d.non_gst.amount" "1:40000"
want "register rows" "d.invoices.length" 7
want "first invoice" "(i=>i.invoice_no+':'+i.date+':'+i.document_type+':'+i.taxable+':'+i.total)(d.invoices[0])" "FX/001:2026-10-01:tax_invoice:65000:68300"
want "bill of supply invoice" "d.invoices.find(i=>i.invoice_no=='FX/006').document_type" "bill_of_supply"
want "00:10 IST invoice dated 10-02" "d.invoices.find(i=>i.invoice_no=='FX/004').date" "2026-10-02"
want "register tax totals" "d.invoices.reduce((a,i)=>a+i.cgst+i.sgst,0)" 22225

echo "== hourly + weekday =="
get "$OWNER" "/reports/hourly?$R"
want "24 hours" "d.hours.length" 24
want "hour 12" "d.hours[12].bills+':'+d.hours[12].sales" "1:68300"
want "hour 0 (IST)" "d.hours[0].bills+':'+d.hours[0].sales" "1:57800"
want "hour 23" "d.hours[23].sales" 31500
want "peak hour" "d.peak_hour" 20
want "thursday (10-01)" "d.weekdays[4].name+':'+d.weekdays[4].sales" "Thursday:180100"
want "friday (10-02)" "d.weekdays[5].sales" 133200
want "saturday (10-03)" "d.weekdays[6].sales+':'+d.weekdays[6].avg_per_day" "190500:190500"
want "sunday empty" "d.weekdays[0].sales" 0

echo "== staff performance =="
get "$OWNER" "/reports/staff?$R"
SW="d.staff.find(x=>x.name.toLowerCase().includes('waiter'))"
SC="d.staff.find(x=>x.name.toLowerCase().includes('cashier'))"
SM="d.staff.find(x=>x.name.toLowerCase().includes('manager'))"
want "waiter orders/sales/avg/discount" "(x=>x.orders+':'+x.sales+':'+x.average_bill+':'+x.discounts)($SW)" "3:206400:68800:8500"
want "cashier orders/sales/discount" "(x=>x.orders+':'+x.sales+':'+x.discounts)($SC)" "3:181900:5000"
want "cashier bills generated" "(x=>x.bills_made+':'+x.billed_amount)($SC)" "6:446000"
want "manager" "(x=>x.orders+':'+x.sales+':'+x.bills_made+':'+x.billed_amount)($SM)" "1:115500:1:57800"
want "total orders" "d.totals.orders" 7

echo "== shift / cash =="
get "$OWNER" "/reports/shifts?$R"
want "3 shifts" "d.shifts.length" 3
want "shift A" "(s=>s.opening_cash+':'+s.cash_sales+':'+s.upi_sales+':'+s.card_sales+':'+s.expected_cash+':'+s.closing_cash+':'+s.difference)(d.shifts[0])" "200000:99800:50000:30300:299800:299500:-300"
want "shift B" "(s=>s.opening_cash+':'+s.cash_sales+':'+s.expected_cash+':'+s.closing_cash+':'+s.difference)(d.shifts[1])" "100000:40000:140000:141000:1000"
want "shift C open" "(s=>s.cash_sales+':'+s.expected_cash+':'+s.closing_cash+':'+s.difference+':'+s.closed_at)(d.shifts[2])" "75000:125000:null:null:null"

echo "== discounts =="
get "$OWNER" "/reports/discounts?$R"
want "two discounted bills" "d.bills.length" 2
want "total discount" "d.totals.discount" 13500
want "percent bill" "(b=>b.invoice_no+':'+b.discount_type+':'+b.discount_value+':'+b.discount_amount)(d.bills[0])" "FX/002:percent:1000:8500"
want "percent bill given by (manager)" "d.bills[0].given_by.toLowerCase().includes('manager')" true
want "flat bill given by owner" "(b=>b.invoice_no+':'+b.discount_type+':'+b.discount_amount+':'+b.given_by.toLowerCase().includes('owner'))(d.bills[1])" "FX/006:flat:5000:true"
want "by user" "d.by_user.length" 2

echo "== profit (taxable ex-GST + non-GST items - expenses) =="
get "$OWNER" "/reports/profit?$R"
want "taxable sales" "d.taxable_sales" 441500
want "non gst sales" "d.non_gst_sales" 40000
want "net sales" "d.net_sales" 481500
want "expenses total (09-15 rent is outside)" "d.expenses_total" 135000
want "expenses by category" "d.expenses.map(e=>e.category+'='+e.amount).join(',')" "FX Rent=100000,FX Vegetables=35000"
want "profit" "d.profit" 346500
want "margin" "d.margin_pct" 71.96

echo "== today widget (fixture bill paid now, one open order, one billed order) =="
get "$OWNER" "/reports/today"
want "today sales" "d.sales" 15800
want "today bills" "d.bills" 1
want "today average" "d.average_bill" 15800
want "top items" "d.top_items.length+':'+d.top_items[0].item+':'+d.top_items[0].qty" "1:FX Cold Coffee:1"
want "payment split" "d.payments.find(p=>p.method=='cash').amount" 15800
want "open orders (open + billed)" "d.open_orders" 2

echo "== CSV downloads =="
for p in $PATHS; do
  [ $p = today ] && continue
  get "$OWNER" "/reports/$p?$R&format=csv"
  ct=$(grep -i '^content-type' "$HDR" | tr -d '\r'); cd=$(grep -i '^content-disposition' "$HDR" | tr -d '\r')
  if [ "$CODE" = 200 ] && echo "$ct" | grep -qi 'text/csv' && echo "$cd" | grep -qi 'attachment; filename=".*2026-10-01_to_2026-10-03.csv"'; then ok "csv /reports/$p headers"; else bad "csv /reports/$p: $CODE $ct $cd"; fi
done
get "$OWNER" "/reports/gst?$R&format=csv"
has "$OUT" "Invoice no,Date,Document type" "gst csv header row"
has "$OUT" "FX/001,2026-10-01,tax_invoice,5,650.00,16.25,16.25,0.00,0.50,683.00" "gst csv row in rupees"
get "$OWNER" "/reports/summary?$R&format=csv"
has "$OUT" "^Total,7,4850.00,135.00,100.00,4415.00,111.12,111.13,400.00,0.75,5038.00" "summary csv totals row"
get "$MANAGER" "/reports/items?$R&format=csv"
has "$OUT" "FX Cold Coffee,FX Beverages,Per piece,3,,2,450.00" "item csv row"
status "cashier csv is refused" 403 "$CASHIER" "/reports/summary?$R&format=csv"
status "unknown format" 400 "$OWNER" "/reports/summary?$R&format=xml"

echo "== validation =="
status "bad from date"        400 "$OWNER" "/reports/summary?from=2026-13-45&to=2026-10-03"
status "bad to date"          400 "$OWNER" "/reports/summary?from=2026-10-01&to=yesterday"
status "from after to"        400 "$OWNER" "/reports/summary?from=2026-10-05&to=2026-10-01"
status "range of 367 days"    400 "$OWNER" "/reports/items?from=2025-10-01&to=2026-10-02"
status "range of 366 days ok" 200 "$OWNER" "/reports/items?from=2025-10-01&to=2026-10-01"
status "bad date on csv"      400 "$OWNER" "/reports/gst?from=abc&to=2026-10-03&format=csv"
status "bad date on shifts"   400 "$OWNER" "/reports/shifts?from=2026-1-1&to=2026-10-03"
status "defaults to today"    200 "$OWNER" "/reports/summary"


echo "== Daily bills: cash and online, day by day =="
get "$OWNER" "/reports/register?$R&mode=all"; cp "$OUT" "$TMP/reg_all.json"
get "$OWNER" "/reports/register?$R&mode=cash"; cp "$OUT" "$TMP/reg_cash.json"
get "$OWNER" "/reports/register?$R&mode=online"; cp "$OUT" "$TMP/reg_online.json"
get "$OWNER" "/reports/payments?$R"; cp "$OUT" "$TMP/pay.json"
TW=$(cygpath -m "$TMP" 2>/dev/null || echo "$TMP") # node needs a path it understands on Windows
chk() { # label  node-expression (all, cash, online, pay are parsed JSON)
  local got
  got=$(node -e "const fs=require('fs');const r=(f)=>JSON.parse(fs.readFileSync('$TW/'+f,'utf8'));const all=r('reg_all.json'),cash=r('reg_cash.json'),online=r('reg_online.json'),pay=r('pay.json');const sum=(a,k)=>a.reduce((n,x)=>n+x[k],0);console.log(String($2))" 2>&1)
  if [ "$got" = "true" ]; then ok "$1"; else bad "$1 (got $got)"; fi
}
chk "the days add up to the totals (bills, cash, online, total)" "sum(all.days,'bills')===all.totals.bills && sum(all.days,'cash')===all.totals.cash && sum(all.days,'online')===all.totals.online && sum(all.days,'total')===all.totals.total"
chk "cash + online = the day totals, every day" "all.days.every(d=>d.cash+d.online===d.total)"
chk "cash total matches the Payments report" "all.totals.cash===(pay.modes.find(m=>m.method==='cash')||{amount:0}).amount"
chk "online total = UPI + card + other of the Payments report" "all.totals.online===pay.modes.filter(m=>m.method!=='cash').reduce((n,m)=>n+m.amount,0)"
chk "there are bills to look at" "all.totals.bills>0 && all.bills.length===all.totals.bills"
chk "every bill lists what was sold" "all.bills.every(b=>b.items.length>0)"
chk "every bill says how it was paid" "all.bills.every(b=>b.methods.length>0 && sum(b.methods,'amount')===b.total)"
chk "filter CASH: only bills that took cash" "cash.bills.length>0 && cash.bills.every(b=>b.cash>0)"
chk "filter CASH: their cash adds up to the cash total" "sum(cash.bills,'cash')===all.totals.cash && cash.matched.amount===all.totals.cash && cash.matched.bills===cash.bills.length"
chk "filter CASH: each row shows its cash part" "cash.bills.every(b=>b.shown===b.cash)"
chk "filter ONLINE: only bills that took online money" "online.bills.length>0 && online.bills.every(b=>b.online>0)"
chk "filter ONLINE: their online part adds up to the online total" "sum(online.bills,'online')===all.totals.online && online.matched.amount===all.totals.online && online.matched.bills===online.bills.length"
chk "filter ONLINE: each row shows its online part" "online.bills.every(b=>b.shown===b.online)"
chk "filter ALL: every bill, each row shows the bill total" "all.matched.bills===all.totals.bills && all.matched.amount===all.totals.total && all.bills.every(b=>b.shown===b.total)"
chk "a bill paid by cash AND online (split) shows in BOTH filters" "(()=>{const sp=all.bills.filter(b=>b.cash>0&&b.online>0);return sp.length>0&&sp.every(b=>cash.bills.some(x=>x.id===b.id)&&online.bills.some(x=>x.id===b.id))})()"
chk "a cash-only bill is NOT in the online filter" "(()=>{const co=all.bills.filter(b=>b.cash>0&&b.online===0);return co.length>0&&co.every(b=>!online.bills.some(x=>x.id===b.id))})()"
chk "bills come in time order, with the day on each" "all.bills.every((b,i)=>i===0||all.bills[i-1].paid_at<=b.paid_at) && all.bills.every(b=>/^\d{4}-\d{2}-\d{2}$/.test(b.date))"
status "bad mode is refused" 400 "$OWNER" "/reports/register?$R&mode=bitcoin"
status "bad dates are refused" 400 "$OWNER" "/reports/register?from=nope&to=2026-10-03"
get "$OWNER" "/reports/register?$R&mode=cash&format=csv"
has "$OUT" "Date,Time,Invoice,Order,Items,Paid by,Cash,Online,Bill total" "CSV has the column headings"
has "$HDR" "text/csv" "CSV is a download"
get "$OWNER" "/reports/register?from=2026-01-01&to=2026-01-02&mode=cash"
want "a day with no bills is just empty" "d.bills.length+':'+d.totals.total+':'+d.matched.bills" "0:0:0"

echo "== item-wise: items sold by weight, old whole-unit lines, day by day =="
RW="from=2026-08-12&to=2026-08-14"
get "$OWNER" "/reports/items?$RW"
PEDA="d.items.find(i=>i.item=='FX Peda')"
want "peda is an item sold by weight" "($PEDA).sold_by" "weight"
want "peda grams = 250 + 500 + 2 old units (2 kg)" "($PEDA).weight_g" 2750
want "peda was in 3 bills" "($PEDA).bills" 3
want "peda amount = 130 + 260 + 1040" "($PEDA).amount" 143000
want "coffee is counted in pieces, never in grams" "(x=>x.sold_by+':'+x.qty+':'+x.weight_g)(d.items.find(i=>i.item=='FX Cold Coffee'))" "unit:2:0"
want "the pieces total leaves out weighed items" "d.totals.qty" 2
want "the weight total is separate" "d.totals.weight_g" 2750
want "the biggest seller of the period is first" "d.items[0].item" "FX Peda"
want "a category shows its own grams" "(c=>c.weight_g+':'+c.qty)(d.categories.find(c=>c.category=='FX Mains'))" "2750:0"
want "total amount" "d.totals.amount" 173000
PID=$(val "($PEDA).item_id")
get "$OWNER" "/reports/items/daily?$RW&item_id=$PID"
want "daily: the item" "d.item+':'+d.sold_by" "FX Peda:weight"
want "daily: three selling days" "d.days.length" 3
want "daily: day 1 is 250 g" "(x=>x.date+':'+x.weight_g+':'+x.amount)(d.days[0])" "2026-08-12:250:13000"
want "daily: day 2 is 500 g" "(x=>x.date+':'+x.weight_g+':'+x.amount)(d.days[1])" "2026-08-13:500:26000"
want "daily: day 3 (old units) is 2 kg" "(x=>x.date+':'+x.weight_g+':'+x.amount+':'+x.bills)(d.days[2])" "2026-08-14:2000:104000:1"
want "daily: totals" "d.totals.weight_g+':'+d.totals.amount+':'+d.totals.bills" "2750:143000:3"
get "$OWNER" "/reports/items/daily?from=2026-01-01&to=2026-01-02&item_id=$PID"
want "daily: a quiet period is simply empty" "d.days.length" 0
status "daily: no item chosen" 400 "$OWNER" "/reports/items/daily?$RW"
status "daily: bad item id" 400 "$OWNER" "/reports/items/daily?$RW&item_id=nope"
status "daily: unknown item" 404 "$OWNER" "/reports/items/daily?$RW&item_id=999999999"
status "daily: cashier refused" 403 "$CASHIER" "/reports/items/daily?$RW&item_id=$PID"
status "daily: manager allowed" 200 "$MANAGER" "/reports/items/daily?$RW&item_id=$PID"
get "$OWNER" "/reports/items?$RW&format=csv"
has "$OUT" "Item,Category,Sold by,Qty (pieces),Weight (kg),Bills,Amount,Share %,Voided qty,Voided amount" "items CSV has kg and bills columns"
has "$OUT" "FX Peda,FX Mains,By weight,,2.75,3,1430.00" "items CSV: peda in kg"
get "$OWNER" "/reports/items/daily?$RW&item_id=$PID&format=csv"
has "$OUT" "2026-08-12,FX Peda,,0.25,1,130.00" "daily CSV: 250 g = 0.25 kg"
echo
echo "passed: $pass   failed: $fail"
[ $fail -eq 0 ]
