#!/usr/bin/env bash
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

CRM=$(curl -s -X POST $B/api/crm/auth/login -H "$J" -d '{"email":"admin@crm.local","password":"Admin@12345"}' | sed -E 's/.*"access_token":"([^"]+)".*/\1/')
call $CRM GET /crm/plans
STARTER=$(node -e "const p=JSON.parse(require('fs').readFileSync('$OUT','utf8'));console.log(p.find(x=>x.code==='starter').id)")
GROWTH=$(node -e "const p=JSON.parse(require('fs').readFileSync('$OUT','utf8'));console.log(p.find(x=>x.code==='growth').id)")

echo "== a new restaurant on the Starter plan =="
EMAIL="plans.$RUN@x.com"
call $CRM POST /crm/onboarding "{\"brand\":{\"name\":\"Plan Test $RUN\"},\"outlet\":{\"name\":\"Plan Main\",\"code\":\"MAIN\",\"city\":\"Pune\",\"state_code\":\"27\"},\"owner\":{\"name\":\"Plan Owner\",\"email\":\"$EMAIL\",\"phone\":\"9876543210\"},\"plan_id\":\"$STARTER\",\"trial_days\":10}"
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

echo "== expiry =="
sql "update subscriptions set ends_at = now() - interval '1 day' where brand_id='$BRAND'"
sleep 6
expect "within the 3-day grace period the app still works" 200 $TOK GET /categories "" $OUTLET
sql "update subscriptions set ends_at = now() - interval '10 days' where brand_id='$BRAND'"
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
