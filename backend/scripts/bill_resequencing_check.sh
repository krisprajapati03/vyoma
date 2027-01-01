#!/usr/bin/env bash
: "${SEED_PASSWORD:?set it to the password used with cmd/seed, or run scripts/run_all_checks.sh}"
# Bill Deletion & Automatic Bill Resequencing (backfill): a CRM-only, per-restaurant switch.
# Off by default; only then can bills be hard-deleted (the row, its payments and any loyalty ledger
# entries are removed for good) and the internal bill sequence backfilled, without ever touching the
# legal tax invoice number of a bill that is still live. Needs the API running and `go run ./cmd/seed`.
#   Usage: API=http://localhost:8090 bash scripts/bill_resequencing_check.sh
B=${API:-http://localhost:8090}
OUT=.brc_out
pass=0; fail=0
J='Content-Type: application/json'
RUN=$RANDOM$RANDOM

ok()   { pass=$((pass+1)); echo "  ok    $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL  $1  -> $(head -c 220 $OUT)"; }
# call <token> <method> <path> [body] [outlet]  -- outlet set => POS call (X-Outlet-ID header); unset => CRM call
call() {
  local tok=$1 m=$2 p=$3 body=$4 o=$5 h=()
  [ -n "$o" ] && h=(-H "X-Outlet-ID: $o")
  if [ -n "$body" ]; then CODE=$(curl -s -o $OUT -w "%{http_code}" -X $m "$B/api$p" -H "Authorization: Bearer $tok" "${h[@]}" -H "$J" -d "$body")
  else CODE=$(curl -s -o $OUT -w "%{http_code}" -X $m "$B/api$p" -H "Authorization: Bearer $tok" "${h[@]}"); fi
}
expect() { local label=$1 want=$2; shift 2; call "$@"; if [ "$CODE" = "$want" ]; then ok "$label ($CODE)"; else bad "$label: wanted $want got $CODE"; fi; }
has()    { if grep -q "$2" $OUT; then ok "$1"; else bad "$1 (missing $2)"; fi; }
hasnt()  { if grep -q "$2" $OUT; then bad "$1 (found $2)"; else ok "$1"; fi; }
jget()   { node -e "let o;try{o=JSON.parse(require('fs').readFileSync('$OUT','utf8'))}catch(e){console.log('');process.exit()};let v=process.argv[1].split('.').reduce((a,k)=>a==null?a:a[k],o);console.log(v==null?'':v)" "$1"; }
eq()     { if [ "$2" = "$3" ]; then ok "$1 ($2)"; else bad "$1: wanted $3 got $2"; fi; }

login()    { curl -s -X POST $B/api/auth/login     -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\",\"app\":\"$3\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/'; }
crmlogin() { curl -s -X POST $B/api/crm/auth/login -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\"}"                  | sed -E 's/.*"access_token":"([^"]+)".*/\1/'; }

ADMIN=$(crmlogin admin@crm.local $SEED_PASSWORD)
OWNER=$(login owner@demo.local $SEED_PASSWORD admin); MANAGER=$(login manager@demo.local $SEED_PASSWORD admin); CASHIER=$(login cashier@demo.local $SEED_PASSWORD pos)
OUTLET=$(curl -s $B/api/me -H "Authorization: Bearer $OWNER" | sed -E 's/.*"outlets":\[\{"id":"([^"]+)".*/\1/')

call $ADMIN GET "/crm/brands?q=Demo%20Cafe"
BRAND=$(jget 0.id)
[ -n "$BRAND" ] && ok "found Demo Cafe's brand in the CRM" || { bad "could not find Demo Cafe"; exit 1; }

echo "== off by default, for every restaurant =="
call $ADMIN GET /crm/brands/$BRAND
has "switch starts off" '"bill_resequencing_enabled":false'
call $OWNER GET /me; hasnt "owner's perms do not include bill.delete yet" '"bill.delete"'; hasnt "...or bill.resequence" '"bill.resequence"'
expect "delete route is unreachable while off" 403 $OWNER DELETE /bills/999999999 "" $OUTLET
expect "preview route is unreachable while off" 403 $OWNER GET /bills/resequence/preview "" $OUTLET
expect "run route is unreachable while off" 403 $OWNER POST /bills/resequence/run "" $OUTLET

echo "== only a CRM admin holding the permission may flip the switch =="
call $ADMIN POST /crm/team "{\"name\":\"Test Sales $RUN\",\"email\":\"brc.sales.$RUN@x.com\",\"role\":\"sales\"}"
SALESPW=$(jget temp_password); SALES=$(crmlogin "brc.sales.$RUN@x.com" "$SALESPW")
expect "sales (brands.write, not this switch) is refused" 403 $SALES POST /crm/brands/$BRAND/bill-resequencing '{"enabled":true}'
expect "missing enabled flag refused" 400 $ADMIN POST /crm/brands/$BRAND/bill-resequencing '{}'
expect "super_admin turns it on for Demo Cafe" 200 $ADMIN POST /crm/brands/$BRAND/bill-resequencing '{"enabled":true}'
has "response confirms on" '"bill_resequencing_enabled":true'
call $ADMIN GET /crm/brands/$BRAND; has "brand record shows it on" '"bill_resequencing_enabled":true'
sleep 6 # the POS permission cache (internal/auth.Guard) refreshes at most every 5s

echo "== a second, brand-new restaurant is never affected =="
call $ADMIN POST /crm/leads "{\"business_name\":\"BRC Other $RUN\",\"contact_name\":\"Other\",\"phone\":\"9$(printf '%09d' $((RUN % 1000000000)))\"}"
LEAD2=$(jget id)
call $ADMIN GET /crm/plans; STARTER=$(node -e "const p=JSON.parse(require('fs').readFileSync('$OUT','utf8'));console.log(p.find(x=>x.code==='starter').id)")
OEMAIL2="brc.owner2.$RUN@x.com"
call $ADMIN POST /crm/onboarding "{\"lead_id\":\"$LEAD2\",\"brand\":{\"name\":\"BRC Other $RUN\"},\"outlet\":{\"name\":\"Other Main\",\"code\":\"MAIN\",\"city\":\"Pune\",\"state_code\":\"27\"},\"owner\":{\"name\":\"Other Owner\",\"email\":\"$OEMAIL2\",\"phone\":\"9876543210\"},\"plan_id\":\"$STARTER\",\"trial_days\":10}"
BRAND2=$(jget brand_id); OUTLET2=$(jget outlet_id); OWNPW2=$(jget temp_password)
call $ADMIN GET /crm/brands/$BRAND2; has "the new restaurant starts off" '"bill_resequencing_enabled":false'
OWNER2=$(login "$OEMAIL2" "$OWNPW2" admin)
call $OWNER2 GET /me; hasnt "its owner has no bill.delete" '"bill.delete"'
expect "its owner cannot reach the resequence routes either" 403 $OWNER2 GET /bills/resequence/preview "" $OUTLET2

echo "== with it on: /me and role-based access =="
call $OWNER GET /me; has "owner now has bill.delete" '"bill.delete"'; has "...and bill.resequence" '"bill.resequence"'
call $MANAGER GET /me; hasnt "manager was not given this (owner only)" '"bill.delete"'
call $CASHIER GET /me; hasnt "cashier was not given this either" '"bill.delete"'
expect "manager is refused" 403 $MANAGER DELETE /bills/999999999 "" $OUTLET
expect "cashier is refused" 403 $CASHIER GET /bills/resequence/preview "" $OUTLET

echo "== set up 5 paid bills to delete + backfill =="
call $OWNER POST /categories '{"name":"BRC Cat"}'; CAT=$(jget id)
call $OWNER POST /items "{\"category_id\":\"$CAT\",\"name\":\"BRC Item\",\"food_type\":\"veg\",\"price\":10000}"; ITEM=$(jget id)
call $OWNER POST /tables/bulk '{"prefix":"BR","count":5,"seats":2}'
call $OWNER GET /tables
TABLES=$(node -e "const t=JSON.parse(require('fs').readFileSync('$OUT','utf8')).filter(a=>a.name.startsWith('BR'));console.log(t.map(x=>x.id).join(' '))")
call $CASHIER POST /shifts/open '{"opening_cash":0}' "$OUTLET" >/dev/null 2>&1 || true

declare -a BILLID INVNO ORDID
i=0
for T in $TABLES; do
  i=$((i+1))
  call $CASHIER POST /orders/send "{\"table_id\":\"$T\",\"items\":[{\"item_id\":\"$ITEM\",\"qty\":1}]}" "$OUTLET"; ORD=$(jget id)
  ORDID[$i]=$ORD
  call $CASHIER POST /orders/$ORD/bill '{}' "$OUTLET"
  BILLID[$i]=$(jget bill.id); INVNO[$i]=$(jget bill.invoice_no)
  SEQ=$(jget bill.bill_seq_no)
  eq "bill #$i gets internal bill_seq_no=$i" "$SEQ" "$i"
  TOTAL=$(jget bill.grand_total)
  call $CASHIER POST /bills/${BILLID[$i]}/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$TOTAL}]}" "$OUTLET"
done
eq "5 distinct bills were created" "$(printf '%s\n' "${BILLID[@]}" | sort -u | wc -l | tr -d ' ')" 5

echo "== unauthorized deletion, validation, then delete bills 2 and 4 =="
expect "cashier cannot delete (403)" 403 $CASHIER DELETE /bills/${BILLID[2]} '{"reason":"nope"}' "$OUTLET"
expect "a reason is required" 400 $OWNER DELETE /bills/${BILLID[2]} '{"reason":""}' "$OUTLET"
expect "unknown bill is 404" 404 $OWNER DELETE /bills/999999999 '{"reason":"test"}' "$OUTLET"
expect "owner deletes bill #2" 200 $OWNER DELETE /bills/${BILLID[2]} '{"reason":"duplicate entry, customer walked in twice"}' "$OUTLET"
has "response confirms deletion" '"deleted":true'
expect "deleting it again is now just not found (row is gone)" 404 $OWNER DELETE /bills/${BILLID[2]} '{"reason":"again"}' "$OUTLET"
expect "owner deletes bill #4" 200 $OWNER DELETE /bills/${BILLID[4]} '{"reason":"test order, not a real sale"}' "$OUTLET"

echo "== a delete is HARD: the row, its invoice number and its payments are gone for good =="
expect "the deleted bill can no longer be looked up at all" 404 $CASHIER GET /bills/${BILLID[2]} "" "$OUTLET"
expect "...same for the other one" 404 $CASHIER GET /bills/${BILLID[4]} "" "$OUTLET"
expect "its own invoice number can no longer be found by search either" 200 $CASHIER GET "/bills/find?q=${INVNO[2]}" "" "$OUTLET"
hasnt "...it is simply not there" "${INVNO[2]}"

echo "== order history no longer shows an invoice for an order whose bill was hard-deleted =="
call $MANAGER GET "/orders?status=paid" "" "$OUTLET"
node -e "
const rows=JSON.parse(require('fs').readFileSync('$OUT','utf8')).rows;
const two=rows.find(r=>r.id==='${ORDID[2]}'), four=rows.find(r=>r.id==='${ORDID[4]}');
process.exit(two&&four&&two.invoice_no===''&&four.invoice_no===''&&two.bill_deleted===false&&four.bill_deleted===false?0:1)
" && ok "both orders still show up, now with no invoice number (the bill row is gone, not merely flagged)" || bad "order history still shows a trace of the deleted bill"

echo "== preview: bills 1,3,5 should become 1,2,3; nothing is written yet =="
expect "preview" 200 $OWNER GET /bills/resequence/preview "" $OUTLET
node -e "
const p=JSON.parse(require('fs').readFileSync('$OUT','utf8'));
console.log('       preview: '+JSON.stringify(p.map(x=>({inv:x.invoice_no,old:x.old_seq_no,new:x.new_seq_no,ch:x.changed}))));
process.exit(p.length===3
  && p[0].old_seq_no===1 && p[0].new_seq_no===1 && p[0].changed===false
  && p[1].old_seq_no===3 && p[1].new_seq_no===2 && p[1].changed===true
  && p[2].old_seq_no===5 && p[2].new_seq_no===3 && p[2].changed===true
  ? 0 : 1)" && ok "preview plans exactly 1,2,3 with no gaps (the spec's own worked example)" || bad "preview plan is wrong"
call $OWNER GET /bills/resequence/preview "" $OUTLET
PREVIEW_AGAIN=$(cat $OUT)
call $CASHIER GET /bills/find?q=${INVNO[1]} "" $OUTLET
has "bill #1 is unaffected so far (still findable, nothing run yet)" "${INVNO[1]}"

echo "== run backfill, then verify it is idempotent =="
expect "owner runs backfill" 200 $OWNER POST /bills/resequence/run "" $OUTLET
eq "3 live bills, 2 renumbered" "$(jget bills_count)-$(jget renumbered)" "3-2"
call $CASHIER GET /bills/${BILLID[1]} "" "$OUTLET"; eq "bill #1 keeps its invoice number after backfill" "$(jget bill.invoice_no)" "${INVNO[1]}"; eq "bill #1's internal number is unchanged (was already 1)" "$(jget bill.bill_seq_no)" 1
call $CASHIER GET /bills/${BILLID[3]} "" "$OUTLET"; eq "bill #3 keeps its invoice number after backfill" "$(jget bill.invoice_no)" "${INVNO[3]}"; eq "bill #3 is renumbered to 2" "$(jget bill.bill_seq_no)" 2
call $CASHIER GET /bills/${BILLID[5]} "" "$OUTLET"; eq "bill #5 keeps its invoice number after backfill" "$(jget bill.invoice_no)" "${INVNO[5]}"; eq "bill #5 is renumbered to 3" "$(jget bill.bill_seq_no)" 3
expect "run it again" 200 $OWNER POST /bills/resequence/run "" $OUTLET
eq "second run touches nothing (already in order)" "$(jget renumbered)" 0

echo "== no duplicate internal bill numbers anywhere in the outlet =="
call $OWNER GET /bills/resequence/preview "" $OUTLET
node -e "
const p=JSON.parse(require('fs').readFileSync('$OUT','utf8'));
const nums=p.map(x=>x.new_seq_no);
process.exit(new Set(nums).size===nums.length?0:1)" && ok "every internal bill number is unique" || bad "duplicate bill number found"

echo "== a deleted bill frees its order for a brand new bill (a fresh invoice number is issued) =="
T6=$(node -e "console.log('${TABLES}'.split(' ')[0])")
call $CASHIER POST /orders/send "{\"table_id\":\"$T6\",\"items\":[{\"item_id\":\"$ITEM\",\"qty\":1}]}" "$OUTLET"; O6=$(jget id)
call $CASHIER POST /orders/$O6/bill '{}' "$OUTLET"; B6=$(jget bill.id); INV6=$(jget bill.invoice_no)
expect "owner deletes the freshly billed (still unpaid) bill" 200 $OWNER DELETE /bills/$B6 '{"reason":"wrong table, redo"}' "$OUTLET"
expect "a deleted bill is simply gone, so paying it 404s now (not 409)" 404 $CASHIER POST /bills/$B6/pay '{"payments":[{"method":"cash","amount":100}]}' "$OUTLET"
call $CASHIER POST /orders/$O6/bill '{}' "$OUTLET"; B6B=$(jget bill.id); INV6B=$(jget bill.invoice_no)
[ "$B6B" != "$B6" ] && ok "billing the same order again makes a NEW bill row" || bad "same bill row reused after delete"
[ "$INV6B" != "$INV6" ] && ok "...with its own new, never-reused invoice number ($INV6 -> $INV6B)" || bad "invoice number was reused"
call $CASHIER POST /bills/$B6B/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$(jget bill.grand_total)}]}" "$OUTLET" 2>/dev/null
expect "the deleted bill's row is gone, old invoice number included" 404 $CASHIER GET /bills/$B6 "" "$OUTLET"

echo "== a void bill cannot be deleted =="
T7=$(node -e "console.log('${TABLES}'.split(' ')[1])")
call $CASHIER POST /orders/send "{\"table_id\":\"$T7\",\"items\":[{\"item_id\":\"$ITEM\",\"qty\":1}]}" "$OUTLET"; O7=$(jget id)
call $CASHIER POST /orders/$O7/bill '{}' "$OUTLET"; B7=$(jget bill.id)
call $MANAGER POST /orders/$O7/cancel '{"reason":"customer left before paying"}' "$OUTLET"
expect "a void bill cannot be deleted" 409 $OWNER DELETE /bills/$B7 '{"reason":"try anyway"}' "$OUTLET"

echo "== bulk delete: many bills in one call, one shared reason, a bad id among them doesn't block the rest =="
declare -a BULKID
bi=0
for n in 2 3 4; do
  bi=$((bi+1))
  Tn=$(node -e "console.log('${TABLES}'.split(' ')[$n])")
  call $CASHIER POST /orders/send "{\"table_id\":\"$Tn\",\"items\":[{\"item_id\":\"$ITEM\",\"qty\":1}]}" "$OUTLET"; ORDn=$(jget id)
  call $CASHIER POST /orders/$ORDn/bill '{}' "$OUTLET"; BULKID[$bi]=$(jget bill.id)
  TOTALn=$(jget bill.grand_total)
  call $CASHIER POST /bills/${BULKID[$bi]}/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$TOTALn}]}" "$OUTLET"
done
expect "cashier cannot bulk-delete (403)" 403 $CASHIER POST /bills/delete-bulk "{\"ids\":[\"${BULKID[1]}\"],\"reason\":\"nope\"}" "$OUTLET"
expect "a reason is required" 400 $OWNER POST /bills/delete-bulk "{\"ids\":[\"${BULKID[1]}\"],\"reason\":\"\"}" "$OUTLET"
expect "at least one id is required" 400 $OWNER POST /bills/delete-bulk '{"ids":[],"reason":"month-end cleanup"}' "$OUTLET"
expect "owner bulk-deletes 2 real bills plus one already-deleted bill in the same call" 200 $OWNER POST /bills/delete-bulk "{\"ids\":[\"${BULKID[1]}\",\"${BULKID[2]}\",\"${BILLID[2]}\"],\"reason\":\"month-end cleanup\"}" "$OUTLET"
node -e "
const r=JSON.parse(require('fs').readFileSync('$OUT','utf8'));
const byId=Object.fromEntries(r.results.map(x=>[x.id,x]));
process.exit(r.count===3 && r.deleted===2
  && byId['${BULKID[1]}']?.deleted===true && byId['${BULKID[2]}']?.deleted===true
  && byId['${BILLID[2]}']?.deleted===false && typeof byId['${BILLID[2]}'].error==='string'
  ? 0 : 1)" && ok "2 of 3 deleted; the one already-deleted bill is reported per-id, not fatal to the batch" || bad "bulk delete result shape is wrong"
expect "bulk-deleted bill #1's row is gone" 404 $CASHIER GET /bills/${BULKID[1]} "" "$OUTLET"
call $CASHIER GET /bills/${BULKID[3]} "" "$OUTLET"; hasnt "the bill left out of the batch is still live" '"deleted":true'

echo "== persists after logout/login (it is read from the database, not the token) =="
OWNER=$(login owner@demo.local $SEED_PASSWORD admin)
call $OWNER GET /me; has "still on after a fresh login" '"bill.delete"'

echo "== turn it off again: the feature disappears everywhere at once =="
expect "super_admin turns it off" 200 $ADMIN POST /crm/brands/$BRAND/bill-resequencing '{"enabled":false}'
sleep 6
call $OWNER GET /me; hasnt "owner's perms lose bill.delete" '"bill.delete"'
expect "the routes are unreachable again" 403 $OWNER GET /bills/resequence/preview "" $OUTLET
expect "delete is unreachable again" 403 $OWNER DELETE /bills/${BILLID[1]} '{"reason":"x"}' "$OUTLET"
call $CASHIER GET /bills/${BILLID[3]} "" "$OUTLET"
has "numbers already assigned are kept as they were (not wiped)" '"bill_seq_no":2'

echo "== ordinary POS billing, payment and reporting still work throughout =="
T8=$(node -e "console.log('${TABLES}'.split(' ')[2])")
expect "a normal order still bills and pays fine" 201 $CASHIER POST /orders/send "{\"table_id\":\"$T8\",\"items\":[{\"item_id\":\"$ITEM\",\"qty\":1}]}" "$OUTLET"
O8=$(jget id)
call $CASHIER POST /orders/$O8/bill '{}' "$OUTLET"; B8=$(jget bill.id); T8TOTAL=$(jget bill.grand_total)
expect "payment still works" 200 $CASHIER POST /bills/$B8/pay "{\"payments\":[{\"method\":\"cash\",\"amount\":$T8TOTAL}]}" "$OUTLET"
expect "manager history still lists everything" 200 $MANAGER GET "/orders?status=paid" "" "$OUTLET"

call $CASHIER POST /shifts/close '{"closing_cash":0}' "$OUTLET" >/dev/null 2>&1 || true
rm -f $OUT
echo
echo "passed=$pass failed=$fail"
[ $fail -eq 0 ]
