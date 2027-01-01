#!/usr/bin/env bash
: "${SEED_PASSWORD:?set it to the password used with cmd/seed, or run scripts/run_all_checks.sh}"
# Checks that the CRM's plans and subscriptions really control the restaurant side:
# plan features, expiry (with grace), suspension. Needs the API running + seed.
# Usage: API=http://localhost:8090 PGDB=pos_test bash scripts/plans_check.sh
B=${API:-http://localhost:8090}
PGDB=${PGDB:-pos_test}
OUT=.pc_out
pass=0; fail=0
J='Content-Type: application/json'
RUN=$RANDOM$RANDOM

ok()  { pass=$((pass+1)); echo "  ok    $1"; }
bad() { fail=$((fail+1)); echo "  FAIL  $1 -> $(head -c 200 $OUT)"; }
call() { # token method path [body] [outlet]
  local tok=$1 m=$2 p=$3 body=$4 o=$5 h=()
  [ -n "$o" ] && h=(-H "X-Outlet-ID: $o")
  if [ -n "$body" ]; then CODE=$(curl -s -o $OUT -w "%{http_code}" -X $m "$B/api$p" -H "Authorization: Bearer $tok" "${h[@]}" -H "$J" -d "$body")
  else CODE=$(curl -s -o $OUT -w "%{http_code}" -X $m "$B/api$p" -H "Authorization: Bearer $tok" "${h[@]}"); fi
}
expect() { local label=$1 want=$2; shift 2; call "$@"; if [ "$CODE" = "$want" ]; then ok "$label ($CODE)"; else bad "$label: wanted $want got $CODE"; fi; }
jget() { node -e "let o;try{o=JSON.parse(require('fs').readFileSync('$OUT','utf8'))}catch(e){console.log('');process.exit()};let v=process.argv[1].split('.').reduce((a,k)=>a==null?a:a[k],o);console.log(v==null?'':v)" "$1"; }
sql() { docker exec pos_postgres psql -U pos -d $PGDB -qtAc "$1" >/dev/null; }

CRM=$(curl -s -X POST $B/api/crm/auth/login -H "$J" -d '{"email":"admin@crm.local","password":"'"$SEED_PASSWORD"'"}' | sed -E 's/.*"access_token":"([^"]+)".*/\1/')
call $CRM GET /crm/plans
STARTER=$(node -e "const p=JSON.parse(require('fs').readFileSync('$OUT','utf8'));console.log(p.find(x=>x.code==='starter').id)")
GROWTH=$(node -e "const p=JSON.parse(require('fs').readFileSync('$OUT','utf8'));console.log(p.find(x=>x.code==='growth').id)")

echo "== a new restaurant on the Starter plan =="
EMAIL="plans.$RUN@x.com"
call $CRM POST /crm/leads "{\"business_name\":\"Plan Test $RUN\",\"contact_name\":\"Plan Owner\",\"phone\":\"9876543210\"}"
PLEAD=$(jget id)
call $CRM POST /crm/onboarding "{\"lead_id\":\"$PLEAD\",\"brand\":{\"name\":\"Plan Test $RUN\"},\"outlet\":{\"name\":\"Plan Main\",\"code\":\"MAIN\",\"city\":\"Pune\",\"state_code\":\"27\"},\"owner\":{\"name\":\"Plan Owner\",\"email\":\"$EMAIL\",\"phone\":\"9876543210\"},\"plan_id\":\"$STARTER\",\"trial_days\":10}"
BRAND=$(jget brand_id); PW=$(jget temp_password)
login() { curl -s -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$EMAIL\",\"password\":\"$PW\",\"app\":\"admin\"}"; }
TOK=$(login | sed -E 's/.*"access_token":"([^"]+)".*/\1/')
call $TOK GET /me; OUTLET=$(node -e "console.log(JSON.parse(require('fs').readFileSync('$OUT','utf8')).outlets[0].id)")
node -e "const f=JSON.parse(require('fs').readFileSync('$OUT','utf8')).features;process.exit(f.qr_ordering===false&&f.inventory===false?0:1)" && ok "/me says Starter has no QR ordering and no inventory" || bad "features wrong"
expect "inventory is blocked by the plan" 403 $TOK GET /stock/materials "" $OUTLET
has_msg() { grep -q "$1" $OUT && ok "$2" || bad "$2"; }
has_msg "not included in your plan" "the message explains it is a plan limit"
call $TOK GET /outlet "" $OUTLET
BODY=$(node -e "const o=JSON.parse(require('fs').readFileSync('$OUT','utf8'));o.qr_enabled=true;console.log(JSON.stringify(o))")
expect "cannot switch QR ordering on" 403 $TOK PUT /outlet "$BODY" $OUTLET
expect "normal admin pages still work" 200 $TOK GET /categories "" $OUTLET

echo "== upgrade to Growth: features appear (cache is 10 seconds) =="
call $CRM GET /crm/brands/$BRAND/subscriptions; SUB=$(node -e "console.log(JSON.parse(require('fs').readFileSync('$OUT','utf8'))[0].id)")
expect "finance/admin changes the plan" 200 $CRM POST /crm/subscriptions/$SUB/change-plan "{\"plan_id\":\"$GROWTH\"}"
sleep 11
expect "inventory now works" 200 $TOK GET /stock/materials "" $OUTLET
expect "QR ordering can be switched on" 204 $TOK PUT /outlet "$BODY" $OUTLET

echo "== modules: a plan that only has billing =="
ALLOFF='{"staff_mgmt":false,"hr":false,"payroll":false,"expenses":false,"inventory":false,"reports":false,"qr_ordering":false}'
call $CRM POST /crm/plans "{\"code\":\"bill$RUN\",\"name\":\"Billing only $RUN\",\"price_monthly\":10000,\"price_yearly\":100000,\"max_outlets\":3,\"max_users\":15,\"features\":$ALLOFF}"
BILLONLY=$(jget id)
call $CRM GET /crm/brands/$BRAND/subscriptions; SUB=$(node -e "console.log(JSON.parse(require('fs').readFileSync('$OUT','utf8')).find(x=>x.status!=='cancelled').id)")
expect "move the restaurant to the billing-only plan" 200 $CRM POST /crm/subscriptions/$SUB/change-plan "{\"plan_id\":\"$BILLONLY\"}"
sleep 11
expect "core billing/menu still works" 200 $TOK GET /categories "" $OUTLET
expect "staff management is blocked" 403 $TOK GET /users "" $OUTLET
expect "expenses are blocked" 403 $TOK GET /expenses "" $OUTLET
expect "employees are blocked" 403 $TOK GET /employees "" $OUTLET
expect "payroll is blocked" 403 $TOK GET /payroll "" $OUTLET
call $TOK GET /me "" $OUTLET
node -e "const p=JSON.parse(require('fs').readFileSync('$OUT','utf8')).perms;const bad=['staff.manage','hr.manage','salary.manage','expense.manage','inventory.manage','report.view','qr.approve'].filter(x=>p.includes(x));process.exit(bad.length===0&&p.includes('order.void')&&p.includes('menu.manage')?0:1)" && ok "/me lists no module permission, only billing ones (so the menus disappear)" || { bad "/me still lists module permissions"; node -e "console.log('  FAIL   perms:',JSON.parse(require('fs').readFileSync('$OUT','utf8')).perms.join(' '))"; }
call $CRM GET /crm/brands/$BRAND/overview
grep -q '"key":"payroll","label":"Payroll and salary","on":false' $OUT && ok "CRM overview shows payroll as off" || bad "overview payroll"
echo "== modules: add staff + payroll to the plan =="
call $CRM GET /crm/plans
node -e "
const p=JSON.parse(require('fs').readFileSync('$OUT','utf8')).find(x=>x.id==='$BILLONLY');
p.features.staff_mgmt=true;p.features.payroll=true;
console.log(JSON.stringify({name:p.name,price_monthly:p.price_monthly,price_yearly:p.price_yearly,max_outlets:p.max_outlets,max_users:p.max_users,extra_user_monthly:0,extra_user_yearly:0,features:p.features}))" > .pc_plan
expect "edit the plan: staff and payroll on" 200 $CRM PUT /crm/plans/$BILLONLY "$(cat .pc_plan)"
rm -f .pc_plan
sleep 11
expect "staff management works now" 200 $TOK GET /users "" $OUTLET
CODE=$(curl -s -o $OUT -w "%{http_code}" "$B/api/payroll" -H "Authorization: Bearer $TOK" -H "X-Outlet-ID: $OUTLET")
[ "$CODE" != "403" ] && ok "payroll is allowed now ($CODE)" || bad "payroll should be allowed"
expect "expenses stay blocked" 403 $TOK GET /expenses "" $OUTLET

echo "== module price list =="
expect "module catalog" 200 $CRM GET /crm/modules
grep -q '"key":"core"' $OUT && grep -q '"key":"payroll"' $OUT && ok "catalog lists core and payroll" || bad "module catalog"
expect "set the payroll price" 200 $CRM PUT /crm/modules/payroll/price '{"price_monthly":9900,"price_yearly":99000}'
expect "unknown module" 404 $CRM PUT /crm/modules/nothing/price '{"price_monthly":1,"price_yearly":1}'
expect "negative price refused" 400 $CRM PUT /crm/modules/payroll/price '{"price_monthly":-1,"price_yearly":1}'
call $CRM GET /crm/modules; grep -q '"key":"payroll"[^}]*"price_monthly":9900' $OUT && ok "payroll price saved" || bad "payroll price saved"

echo "== expiry =="
sql "update crm.subscriptions set ends_at = now() - interval '1 day' where brand_id='$BRAND'"
sleep 6
expect "within the 3-day grace period the app still works" 200 $TOK GET /categories "" $OUTLET
sql "update crm.subscriptions set ends_at = now() - interval '10 days' where brand_id='$BRAND'"
sleep 11
expect "after the grace period requests are refused (402)" 402 $TOK GET /categories "" $OUTLET
CODE=$(curl -s -o $OUT -w "%{http_code}" -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$EMAIL\",\"password\":\"$PW\",\"app\":\"admin\"}")
[ "$CODE" = "403" ] && grep -q "expired" $OUT && ok "login is refused with an expiry message (403)" || bad "login after expiry got $CODE"
# changing the plan made a NEW subscription (the old one is cancelled): extend the live one
call $CRM GET /crm/brands/$BRAND/subscriptions; SUB=$(node -e "console.log(JSON.parse(require('fs').readFileSync('$OUT','utf8')).find(x=>x.status!=='cancelled').id)")
expect "support extends the subscription" 200 $CRM POST /crm/subscriptions/$SUB/extend '{"days":30}'
sleep 6
CODE=$(curl -s -o $OUT -w "%{http_code}" -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$EMAIL\",\"password\":\"$PW\",\"app\":\"admin\"}")
[ "$CODE" = "200" ] && ok "after extending, the owner can sign in again" || bad "login after extend got $CODE"

echo "== suspension =="
expect "super admin suspends the outlet" 200 $CRM POST /crm/outlets/$OUTLET/status '{"status":"suspended","reason":"unpaid"}'
sleep 6
TOK=$(login | node -e "console.log(JSON.parse(require('fs').readFileSync(0,'utf8')).access_token)")
expect "a suspended outlet cannot be used" 403 $TOK GET /categories "" $OUTLET
expect "super admin activates the outlet again" 200 $CRM POST /crm/outlets/$OUTLET/status '{"status":"active"}'
sleep 6
expect "the outlet works again" 200 $TOK GET /categories "" $OUTLET
expect "super admin suspends the brand" 200 $CRM POST /crm/brands/$BRAND/status '{"is_active":false,"reason":"unpaid"}'
sleep 6
CODE=$(curl -s -o $OUT -w "%{http_code}" -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$EMAIL\",\"password\":\"$PW\",\"app\":\"admin\"}")
[ "$CODE" = "403" ] && ok "a suspended brand cannot sign in (403)" || bad "suspended login got $CODE"

rm -f $OUT
echo
echo "passed: $pass   failed: $fail"
[ $fail -eq 0 ]
