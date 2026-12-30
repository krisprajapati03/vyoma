#!/usr/bin/env bash
: "${SEED_PASSWORD:?set it to the password used with cmd/seed, or run scripts/run_all_checks.sh}"
# Local smoke test for the CRM module: RBAC per CRM role, onboarding, subscriptions, billing, tickets, team.
# Needs the API running with a seeded database (go run ./cmd/seed).
# Usage: API=http://localhost:8084 bash scripts/crm_check.sh
B=${API:-http://localhost:8084}
OUT=$(mktemp)
pass=0; fail=0
J='Content-Type: application/json'
RUN=$RANDOM$RANDOM

field() { sed -E "s/.*\"$1\":\"([^\"]*)\".*/\1/" "$OUT"; }             # first string field
numfield() { sed -E "s/.*\"$1\":([0-9]+).*/\1/" "$OUT"; }
has() { grep -q "$1" "$OUT"; }

login() { # email password -> access token
  curl -s -X POST $B/api/crm/auth/login -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/'
}
# call <token> <method> <path> [body]  -> sets $CODE and $OUT
call() {
  local tok=$1 method=$2 path=$3 body=$4
  if [ -n "$body" ]; then
    CODE=$(curl -s -o "$OUT" -w "%{http_code}" -X "$method" "$B/api$path" -H "Authorization: Bearer $tok" -H "$J" -d "$body")
  else
    CODE=$(curl -s -o "$OUT" -w "%{http_code}" -X "$method" "$B/api$path" -H "Authorization: Bearer $tok")
  fi
}
ok()   { pass=$((pass+1)); echo "  ok    $1"; }
bad()  { fail=$((fail+1)); echo "  FAIL  $1 -> $(head -c 200 "$OUT")"; }
# expect <label> <want-status> <token> <method> <path> [body]
expect() { local label=$1 want=$2; shift 2; call "$@"; if [ "$CODE" = "$want" ]; then ok "$label ($CODE)"; else bad "$label: wanted $want got $CODE"; fi; }
# allowed <label> ...: the role passes the permission check (anything but 401/403)
allowed() { local label=$1; shift; call "$@"; if [ "$CODE" != 403 ] && [ "$CODE" != 401 ]; then ok "$label allowed ($CODE)"; else bad "$label should be allowed, got $CODE"; fi; }
denied()  { local label=$1; shift; call "$@"; if [ "$CODE" = 403 ]; then ok "$label denied (403)"; else bad "$label should be 403, got $CODE"; fi; }
check() { if [ "$2" = "$3" ]; then ok "$1"; else fail=$((fail+1)); echo "  FAIL  $1: wanted '$2' got '$3'"; fi; }

echo "== sign in and create one CRM user per role =="
ADMIN=$(login admin@crm.local $SEED_PASSWORD)
[ -n "$ADMIN" ] && [ "${ADMIN#eyJ}" != "$ADMIN" ] && ok "super admin signs in" || { bad "super admin sign in"; exit 1; }
expect "no token refused" 401 "" GET /crm/access
expect "garbage token refused" 401 "abc.def.ghi" GET /crm/access
declare -A TOK EMAIL
for role in sales support finance; do
  EMAIL[$role]="crm.$role.$RUN@x.com"
  call $ADMIN POST /crm/team "{\"name\":\"Test $role\",\"email\":\"${EMAIL[$role]}\",\"role\":\"$role\"}"
  [ "$CODE" = 201 ] && ok "create $role user" || bad "create $role user ($CODE)"
  PW=$(field temp_password)
  TOK[$role]=$(login ${EMAIL[$role]} "$PW")
  [ -n "${TOK[$role]}" ] && [ "${TOK[$role]#eyJ}" != "${TOK[$role]}" ] && ok "$role signs in with the temporary password" || bad "$role sign in"
done
SALES=${TOK[sales]}; SUPPORT=${TOK[support]}; FINANCE=${TOK[finance]}

echo "== /crm/access tells the app what each role can do =="
call $SALES GET /crm/access; has '"leads.write"' && ok "sales has leads.write" || bad "sales perms"
has '"payments.write"' && bad "sales must not have payments.write" || ok "sales lacks payments.write"
call $SUPPORT GET /crm/access; has '"users.reset"' && ok "support has users.reset" || bad "support perms"
call $ADMIN GET /crm/access; has '"audit.view"' && ok "super admin has audit.view" || bad "admin perms"

echo "== RBAC matrix (403 = denied, otherwise the permission check passed) =="
# route                       super_admin sales support finance
matrix() { # label method path body  then 4 flags in order admin sales support finance (y/n)
  local label=$1 method=$2 path=$3 body=$4; shift 4
  local roles=(ADMIN SALES SUPPORT FINANCE) i=0
  for want in "$@"; do
    local who=${roles[$i]}; i=$((i+1))
    if [ "$want" = y ]; then allowed "$label [$who]" "${!who}" "$method" "$path" "$body"; else denied "$label [$who]" "${!who}" "$method" "$path" "$body"; fi
  done
}
Z=999999999
matrix "GET dashboard"        GET /crm/dashboard ""  y y y y
matrix "GET leads"            GET /crm/leads ""      y y n n
matrix "POST leads"           POST /crm/leads '{}'   y y n n
matrix "POST onboarding"      POST /crm/onboarding '{}' y y n n
matrix "GET brands"           GET /crm/brands ""     y y y n
matrix "PUT brand"            PUT /crm/brands/$Z '{}' y y n n
matrix "POST brand status"    POST /crm/brands/$Z/status '{}' y n n n
matrix "POST add outlet"      POST /crm/brands/$Z/outlets '{}' y y n n
matrix "POST outlet status"   POST /crm/outlets/$Z/status '{}' y n n n
matrix "GET brand users"      GET /crm/brands/$Z/users "" y n y n
matrix "reset restaurant user" POST /crm/restaurant-users/$Z/reset '{}' y n y n
matrix "GET plans"            GET /crm/plans ""      y y n y
matrix "POST plans"           POST /crm/plans '{}'   y n n n
matrix "GET subscriptions"    GET /crm/subscriptions "" y y y y
matrix "assign subscription"  POST /crm/brands/$Z/subscriptions '{}' y y n y
matrix "renew subscription"   POST /crm/subscriptions/$Z/renew '{}' y n n y
matrix "extend subscription"  POST /crm/subscriptions/$Z/extend '{}' y n y y
matrix "extra users"          POST /crm/subscriptions/$Z/extra-users '{}' y n n y
matrix "cancel subscription"  POST /crm/subscriptions/$Z/cancel '{}' y n n y
matrix "change plan"          POST /crm/subscriptions/$Z/change-plan '{}' y n n y
matrix "GET invoices"         GET /crm/invoices ""   y n n y
matrix "POST invoices"        POST /crm/invoices '{}' y n n y
matrix "record payment"       POST /crm/invoices/$Z/payments '{}' y n n y
matrix "GET tickets"          GET /crm/tickets ""    y n y n
matrix "POST tickets"         POST /crm/tickets '{}' y n y n
matrix "GET team"             GET /crm/team ""       y n n n
matrix "POST team"            POST /crm/team '{}'    y n n n
matrix "GET audit"            GET /crm/audit ""      y n n n
matrix "GET reports agents"   GET /crm/reports/agents "" y y n n
matrix "GET reminders"        GET /crm/reminders ""  y y n n
matrix "claim lead"           POST /crm/leads/$Z/claim '{}' y y n n

echo "== plans (super admin) =="
call $ADMIN GET /crm/plans
STARTER=$(sed -E 's/.*"id":"([^"]+)","code":"starter".*/\1/' "$OUT")
GROWTH=$(sed -E 's/.*"id":"([^"]+)","code":"growth".*/\1/' "$OUT")
[ -n "$STARTER" ] && ok "seed plans found" || bad "seed plans"
PC="t$RUN"
expect "create plan" 201 $ADMIN POST /crm/plans "{\"code\":\"$PC\",\"name\":\"Test Plan\",\"price_monthly\":10000,\"price_yearly\":100000,\"max_outlets\":2,\"max_users\":5,\"features\":{\"qr_ordering\":true}}"
PLAN=$(field id)
expect "duplicate plan code refused" 409 $ADMIN POST /crm/plans "{\"code\":\"$PC\",\"name\":\"x\",\"price_monthly\":1,\"price_yearly\":1,\"max_outlets\":1,\"max_users\":1}"
expect "bad plan refused" 400 $ADMIN POST /crm/plans '{"code":"X","name":"","max_outlets":0,"max_users":0}'
expect "update plan" 200 $ADMIN PUT /crm/plans/$PLAN '{"name":"Test Plan 2","price_monthly":12000,"price_yearly":120000,"max_outlets":2,"max_users":5,"features":{"qr_ordering":true,"inventory":true}}'
expect "deactivate plan" 200 $ADMIN POST /crm/plans/$PLAN/active '{"is_active":false}'
PHONE_Z=$(printf '9%09d' $((RUN % 1000000000))); PHONE_A=$(printf '8%09d' $((RUN % 1000000000))); PHONE_C=$(printf '7%09d' $((RUN % 1000000000)))
expect "lead for the deactivated-plan test" 201 $SALES POST /crm/leads "{\"business_name\":\"Zed $RUN\",\"contact_name\":\"Zed\",\"phone\":\"$PHONE_Z\"}"
ZLEAD=$(field id)
expect "onboarding without a lead is refused" 400 $SALES POST /crm/onboarding "{\"brand\":{\"name\":\"Zed\"},\"outlet\":{\"city\":\"Pune\",\"state_code\":\"27\"},\"owner\":{\"name\":\"Zed\",\"email\":\"zed.$RUN@x.com\",\"phone\":\"9876543210\"},\"plan_id\":\"$STARTER\"}"
expect "sales cannot onboard on a deactivated plan" 400 $SALES POST /crm/onboarding "{\"lead_id\":\"$ZLEAD\",\"brand\":{\"name\":\"Zed\"},\"outlet\":{\"name\":\"Zed Main\",\"code\":\"MAIN\",\"city\":\"Pune\",\"state_code\":\"27\"},\"owner\":{\"name\":\"Zed\",\"email\":\"zed.$RUN@x.com\",\"phone\":\"9876543210\"},\"plan_id\":\"$PLAN\"}"
expect "reactivate plan" 200 $ADMIN POST /crm/plans/$PLAN/active '{"is_active":true}'

echo "== leads (sales) =="
expect "create lead" 201 $SALES POST /crm/leads "{\"business_name\":\"Spice Route $RUN\",\"contact_name\":\"Ravi\",\"phone\":\"$PHONE_A\",\"city\":\"Pune\"}"
LEAD=$(field id)
has '"source":"manual"' && ok "lead source defaults to manual" || bad "lead source default"
expect "same phone with +91 and spaces is a re-enquiry, not a new lead" 200 $SALES POST /crm/leads "{\"business_name\":\"Other name\",\"contact_name\":\"Ravi\",\"phone\":\"+91 ${PHONE_A:0:5} ${PHONE_A:5}\",\"notes\":\"called again\"}"
has '"duplicate":true' && has "\"id\":\"$LEAD\"" && ok "duplicate returns the existing lead" || bad "duplicate returns the existing lead"
expect "unknown source refused" 400 $SALES POST /crm/leads "{\"business_name\":\"S\",\"contact_name\":\"S\",\"phone\":\"$PHONE_C\",\"source\":\"carrier-pigeon\"}"
expect "second lead (other phone)" 201 $SALES POST /crm/leads "{\"business_name\":\"Second $RUN\",\"contact_name\":\"Sam\",\"phone\":\"$PHONE_C\",\"source\":\"referral\"}"
LEAD2=$(field id)
expect "editing a lead to a phone another lead has is refused" 409 $SALES PUT /crm/leads/$LEAD2 "{\"business_name\":\"Second $RUN\",\"contact_name\":\"Sam\",\"phone\":\"$PHONE_A\"}"
expect "lead needs a valid phone" 400 $SALES POST /crm/leads '{"business_name":"A","contact_name":"B","phone":"x"}'
expect "lead to demo" 200 $SALES POST /crm/leads/$LEAD/stage '{"stage":"demo"}'
expect "bad stage refused" 400 $SALES POST /crm/leads/$LEAD/stage '{"stage":"won"}'
expect "add note" 201 $SALES POST /crm/leads/$LEAD/notes '{"body":"Asked for a quote"}'
expect "search leads" 200 $SALES GET "/crm/leads?q=Spice%20Route%20$RUN&stage=demo"
has "$LEAD" && ok "search finds the lead" || bad "search finds the lead"
expect "lead detail has notes" 200 $SALES GET /crm/leads/$LEAD
has "Asked for a quote" && ok "note stored" || bad "note stored"
has "Re-enquiry from manual" && ok "re-enquiry written on the lead" || bad "re-enquiry note"

echo "== lead activities, reminders, stages, owner, soft delete =="
for s in contacted demo_done trial_expired not_renewed; do
  expect "stage $s accepted" 200 $SALES POST /crm/leads/$LEAD2/stage "{\"stage\":\"$s\"}"
done
expect "lost with a reason" 200 $SALES POST /crm/leads/$LEAD2/stage '{"stage":"lost","reason":"too expensive"}'
call $SALES GET /crm/leads/$LEAD2; has '"lost_reason":"too expensive"' && ok "lost reason stored" || bad "lost reason stored"
expect "back to new" 200 $SALES POST /crm/leads/$LEAD2/stage '{"stage":"new"}'
expect "bad activity kind refused" 400 $SALES POST /crm/leads/$LEAD2/activities '{"kind":"telepathy","notes":"x"}'
expect "empty activity refused" 400 $SALES POST /crm/leads/$LEAD2/activities '{"kind":"call"}'
expect "log a call" 201 $SALES POST /crm/leads/$LEAD2/activities '{"kind":"call","outcome":"connected","duration_sec":240,"notes":"wants a demo"}'
has '"stage":"contacted"' && ok "first call moves the lead new -> contacted" || bad "first call moves the lead"
RAT=$(date -u -d '-1 minute' +%Y-%m-%dT%H:%M:%SZ)
expect "follow-up with a reminder" 201 $SALES POST /crm/leads/$LEAD2/activities "{\"kind\":\"follow_up\",\"outcome\":\"callback\",\"notes\":\"call after lunch\",\"remind_at\":\"$RAT\"}"
ACT=$(sed -E 's/.*"activity":\{"id":"([0-9]+)".*/\1/' "$OUT")
expect "reminder far in the past refused" 400 $SALES POST /crm/leads/$LEAD2/activities '{"kind":"follow_up","notes":"x","remind_at":"2020-01-01T00:00:00Z"}'
expect "my reminders" 200 $SALES GET /crm/reminders
has "Second $RUN" && ok "due reminder is listed" || bad "due reminder is listed"
expect "mark reminder done" 204 $SALES POST /crm/reminders/$ACT/done
call $SALES GET /crm/reminders; has "Second $RUN" && bad "done reminder still listed" || ok "done reminder disappears"
expect "support cannot log activity" 403 $SUPPORT POST /crm/leads/$LEAD2/activities '{"kind":"call","notes":"x"}'
expect "demo_booked moves the lead to demo" 201 $SALES POST /crm/leads/$LEAD2/activities '{"kind":"call","outcome":"demo_booked"}'
has '"stage":"demo"' && ok "demo_booked -> demo" || bad "demo_booked -> demo"
call $SALES GET /crm/leads/$LEAD2; has '"activities":\[' && has '"calls":2' && ok "lead detail has activities and call count" || bad "lead detail activities"
expect "unassign the lead" 200 $SALES PUT /crm/leads/$LEAD2 "{\"business_name\":\"Second $RUN\",\"contact_name\":\"Sam\",\"phone\":\"$PHONE_C\",\"owner_id\":null,\"stage\":\"demo\"}"
expect "claim an unowned lead" 200 $SALES POST /crm/leads/$LEAD2/claim
expect "claim again refused" 409 $SALES POST /crm/leads/$LEAD2/claim
expect "owner history" 200 $SALES GET /crm/leads/$LEAD2/owner-history
has '"to":"Test sales"' && ok "owner history records the claim" || bad "owner history"
expect "finance cannot claim" 403 $FINANCE POST /crm/leads/$LEAD2/claim
expect "soft delete a lead" 204 $SALES DELETE /crm/leads/$LEAD2
expect "deleted lead is gone from detail" 404 $SALES GET /crm/leads/$LEAD2
call $SALES GET "/crm/leads?q=Second%20$RUN"; has "Second $RUN" && bad "deleted lead still listed" || ok "deleted lead hidden from the list"
expect "a deleted lead's phone can start a new lead" 201 $SALES POST /crm/leads "{\"business_name\":\"Second again $RUN\",\"contact_name\":\"Sam\",\"phone\":\"$PHONE_C\"}"

echo "== website lead capture (service token) =="
MT=${MARKETING_SERVICE_TOKEN:-}
if [ -n "$MT" ]; then
  PHONE_W=$(printf '6%09d' $((RUN % 1000000000)))
  CAP="{\"contact_name\":\"Web Visitor\",\"phone\":\"$PHONE_W\",\"source\":\"website\",\"utm_campaign\":\"diwali-$RUN\",\"message\":\"Need POS for 2 outlets\",\"owner_id\":\"1\",\"stage\":\"paid\"}"
  CODE=$(curl -s -o "$OUT" -w "%{http_code}" -X POST $B/api/marketing/leads/capture -H "$J" -d "$CAP"); check "capture without token refused" 401 "$CODE"
  CODE=$(curl -s -o "$OUT" -w "%{http_code}" -X POST $B/api/marketing/leads/capture -H "$J" -H "X-Service-Token: wrong-token-wrong-token" -d "$CAP"); check "capture with a wrong token refused" 401 "$CODE"
  CODE=$(curl -s -o "$OUT" -w "%{http_code}" -X POST $B/api/marketing/leads/capture -H "$J" -H "X-Service-Token: $MT" -d "$CAP"); check "capture creates a lead" 201 "$CODE"
  WID=$(field id)
  CODE=$(curl -s -o "$OUT" -w "%{http_code}" -X POST $B/api/marketing/leads/capture -H "$J" -H "X-Service-Token: $MT" -d "$CAP"); check "capture again = re-enquiry" 200 "$CODE"
  has '"created":false' && ok "second capture reports created:false" || bad "second capture"
  CODE=$(curl -s -o "$OUT" -w "%{http_code}" -X POST $B/api/marketing/leads/capture -H "$J" -H "X-Service-Token: $MT" -d '{"contact_name":"No phone"}'); check "capture without phone refused" 400 "$CODE"
  CODE=$(curl -s -o "$OUT" -w "%{http_code}" -H "X-Service-Token: $MT" $B/api/crm/leads); check "service token cannot read CRM routes" 401 "$CODE"
  call $SALES GET /crm/leads/$WID
  has '"source":"website"' && has '"is_hot":true' && has '"owner_id":null' && has '"stage":"new"' && has '"reenquiry_count":1' && ok "captured lead is hot, unowned, in stage new, one re-enquiry" || bad "captured lead fields"
else
  echo "  (skipped: set MARKETING_SERVICE_TOKEN on the server and in this shell)"
fi

echo "== sales reports =="
expect "agent report (sales, own numbers)" 200 $SALES GET /crm/reports/agents
has '"name":"Test sales"' && ok "agent report has my row" || bad "agent report row"
has '"name":"Test support"' && bad "sales must see only themselves" || ok "sales sees only their own row"
expect "agent report (admin, everybody)" 200 $ADMIN GET "/crm/reports/agents?from=2026-01-01&to=2026-12-31"
has '"calls":' && ok "agent report has calls" || bad "agent report calls"
expect "bad date refused" 400 $SALES GET "/crm/reports/agents?from=yesterday"
expect "end before start refused" 400 $SALES GET "/crm/reports/agents?from=2026-12-02&to=2026-12-01"
expect "source report" 200 $SALES GET /crm/reports/sources
has '"source":"manual"' && ok "source report groups by source" || bad "source report"
expect "call attempts" 200 $SALES GET "/crm/reports/call-attempts?bucket=0"
has '"buckets":\[' && ok "call attempts buckets" || bad "call attempts buckets"
expect "bad bucket refused" 400 $SALES GET "/crm/reports/call-attempts?bucket=9"
denied "support reports" $SUPPORT GET /crm/reports/agents ""
denied "finance reports" $FINANCE GET /crm/reports/sources ""

echo "== onboarding: brand + outlet + owner + trial in one transaction =="
OEMAIL="owner.$RUN@x.com"
ONB="{\"lead_id\":\"$LEAD\",\"brand\":{\"name\":\"Spice Route $RUN\"},\"outlet\":{\"name\":\"Spice Route Main\",\"code\":\"main\",\"city\":\"Pune\",\"state_code\":\"27\"},\"owner\":{\"name\":\"Ravi Owner\",\"email\":\"$OEMAIL\",\"phone\":\"9876543210\"},\"plan_id\":\"$STARTER\",\"trial_days\":10}"
expect "validation: bad state code" 400 $SALES POST /crm/onboarding "{\"lead_id\":\"$LEAD\",\"brand\":{\"name\":\"B\"},\"outlet\":{\"name\":\"O\",\"code\":\"MAIN\",\"city\":\"C\",\"state_code\":\"MH\"},\"owner\":{\"name\":\"N\",\"email\":\"a@b.co\",\"phone\":\"9876543210\"},\"plan_id\":\"$STARTER\"}"
expect "onboard restaurant" 201 $SALES POST /crm/onboarding "$ONB"
BRAND=$(field brand_id); OUTLET=$(field outlet_id); OWNPW=$(field temp_password)
[ ${#OWNPW} -ge 12 ] && ok "temporary password returned once" || bad "temporary password"
expect "same owner email again" 409 $SALES POST /crm/onboarding "$ONB"
call $SALES GET /crm/leads/$LEAD; has '"stage":"trial"' && ok "lead moved to trial" || bad "lead moved to trial"
has "\"brand_id\":\"$BRAND\"" && ok "lead linked to brand" || bad "lead linked to brand"
expect "converted lead cannot be deleted" 409 $SALES DELETE /crm/leads/$LEAD
OWNTOK=$(curl -s -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$OEMAIL\",\"password\":\"$OWNPW\",\"app\":\"admin\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/')
[ "${OWNTOK#eyJ}" != "$OWNTOK" ] && ok "new owner signs in to the Admin app" || bad "owner sign in"
call $ADMIN GET /crm/brands/$BRAND
has '"code":"MAIN"' && ok "outlet code upper-cased" || bad "outlet code"
has '"sub_status":"trial"' && ok "brand is on trial" || bad "brand trial status"
has '"owner":1' && ok "owner counted in staff" || bad "staff counts"

echo "== setup progress + dashboard attention (read from the restaurant's real data) =="
expect "activation of a new restaurant" 200 $SALES GET /crm/brands/$BRAND/activation
check "5 setup steps" 5 "$(grep -o '"key"' "$OUT" | wc -l | tr -d ' ')"
has '"done":1' && ok "owner signed in counts as done" || bad "owner sign in step"
has '"complete":false' && ok "setup is not complete yet" || bad "complete flag"
expect "activation of unknown restaurant" 404 $SALES GET /crm/brands/$Z/activation
expect "support may read activation" 200 $SUPPORT GET /crm/brands/$BRAND/activation
expect "finance may not read activation" 403 $FINANCE GET /crm/brands/$BRAND/activation
echo "== tenant overview: plan, billing, modules, role access =="
expect "overview of the new tenant" 200 $SALES GET /crm/brands/$BRAND/overview
has '"state":"ok"' && ok "trial tenant can use the POS" || bad "access state ok"
has '"state":"trial_no_invoice"' && ok "billing says trial and no invoice yet" || bad "billing state"
has '"key":"qr_ordering","label":"QR table ordering","on":false' && ok "Starter plan has QR ordering off" || bad "qr_ordering module off"
has '"key":"inventory","label":"Inventory and stock","on":false' && ok "Starter plan has inventory off" || bad "inventory module off"
has '"code":"cashier","name":"[^"]*","app":"POS panel"' && ok "cashier gets the POS panel" || bad "cashier app"
has '"code":"manager","name":"[^"]*","app":"Admin panel"' && ok "manager gets the Admin panel" || bad "manager app"
has '"code":"inventory.manage","label":"[^"]*","blocked":true' && ok "inventory permission shown as blocked by the plan" || bad "blocked permission"
expect "overview of unknown tenant" 404 $SALES GET /crm/brands/$Z/overview
expect "finance may not open the overview" 403 $FINANCE GET /crm/brands/$BRAND/overview
expect "dashboard (super admin)" 200 $ADMIN GET /crm/dashboard
has '"attention":\[' && ok "dashboard lists what needs attention" || bad "dashboard attention"
has '"journey":{' && ok "dashboard has the customer journey" || bad "dashboard journey"
has '"activity":\[' && ok "dashboard has recent activity" || bad "dashboard activity"
has '"setting_up":' && ok "journey counts setting-up restaurants" || bad "journey setting_up"
expect "dashboard (sales)" 200 $SALES GET /crm/dashboard
has '"activity"' && bad "sales must not see the activity feed" || ok "sales does not get the audit-based activity feed"

echo "== subscriptions =="
expect "sales cannot start a PAID subscription" 403 $SALES POST /crm/brands/$BRAND/subscriptions "{\"plan_id\":\"$STARTER\",\"status\":\"active\"}"
expect "sales may start a trial" 201 $SALES POST /crm/brands/$BRAND/subscriptions "{\"plan_id\":\"$STARTER\",\"status\":\"trial\",\"trial_days\":5}"
call $ADMIN GET /crm/brands/$BRAND/subscriptions
SUB=$(sed -E 's/^\[\{"id":"([^"]+)".*/\1/' "$OUT")
check "history keeps the replaced trial" 2 "$(grep -o '"billing_cycle"' "$OUT" | wc -l | tr -d ' ')"
expect "support extends trial by 7 days" 200 $SUPPORT POST /crm/subscriptions/$SUB/extend '{"days":7,"reason":"needs more time"}'
expect "extend 0 days refused" 400 $SUPPORT POST /crm/subscriptions/$SUB/extend '{"days":0}'
expect "finance activates a paid plan with invoice" 201 $FINANCE POST /crm/brands/$BRAND/subscriptions "{\"plan_id\":\"$STARTER\",\"status\":\"active\",\"billing_cycle\":\"monthly\",\"invoice\":true}"
SUB=$(field id); INV=$(field invoice_id)
call $ADMIN GET /crm/leads/$LEAD; has '"stage":"paid"' && ok "lead moved to paid" || bad "lead moved to paid"
call $ADMIN GET /crm/subscriptions?status=active
has "$BRAND" && ok "subscription list filter finds it" || bad "subscription list filter"
call $ADMIN GET /crm/dashboard
has '"mrr":' && has '"leads_by_stage"' && has '"expiring_soon"' && has '"tickets"' && ok "dashboard stats present" || bad "dashboard stats"
MRR=$(numfield mrr); [ "${MRR:-0}" -ge 49900 ] && ok "MRR counts the active plan ($MRR)" || bad "MRR $MRR"

echo "== invoices and payments =="
call $FINANCE GET /crm/invoices/$INV
has '"invoice_no":"CRM/' && ok "invoice number format" || bad "invoice number"
has '"kind":"tax"' && has '"amount":8982' && ok "GST 18% is a separate line (8982 on 49900)" || bad "GST line"
has '"total":58882' && ok "total = fee + GST" || bad "invoice total"
expect "partial payment too big refused" 400 $FINANCE POST /crm/invoices/$INV/payments '{"amount":99999999,"method":"cash"}'
expect "upi payment needs a reference" 400 $FINANCE POST /crm/invoices/$INV/payments '{"method":"upi"}'
expect "unknown method refused" 400 $FINANCE POST /crm/invoices/$INV/payments '{"method":"card","reference":"x"}'
expect "part payment" 201 $FINANCE POST /crm/invoices/$INV/payments '{"amount":10000,"method":"cash"}'
has '"fully_paid":false' && ok "part payment keeps invoice unpaid" || bad "part payment"
expect "rest paid by UPI" 201 $FINANCE POST /crm/invoices/$INV/payments '{"method":"upi","reference":"UPI123456"}'
has '"fully_paid":true' && ok "invoice fully paid" || bad "fully paid"
expect "paid invoice takes no more" 409 $FINANCE POST /crm/invoices/$INV/payments '{"method":"cash"}'
expect "paid invoice cannot be voided" 409 $FINANCE POST /crm/invoices/$INV/void '{}'
call $FINANCE GET "/crm/invoices?status=paid&q=Spice"
has "$INV" && ok "invoice list filter" || bad "invoice list filter"
# an invoice raised for the subscription activates/extends it when paid
BEFORE=$(curl -s $B/api/crm/brands/$BRAND/subscriptions -H "Authorization: Bearer $ADMIN" | grep -o '"ends_at":"[^"]*"' | head -1)
expect "invoice for subscription" 201 $FINANCE POST /crm/invoices "{\"subscription_id\":\"$SUB\"}"
INV2=$(field id)
expect "pay it in full" 201 $FINANCE POST /crm/invoices/$INV2/payments '{"method":"bank","reference":"NEFT-1"}'
AFTER=$(curl -s $B/api/crm/brands/$BRAND/subscriptions -H "Authorization: Bearer $ADMIN" | grep -o '"ends_at":"[^"]*"' | head -1)
[ "$BEFORE" != "$AFTER" ] && ok "paying extended the subscription ($BEFORE -> $AFTER)" || bad "subscription not extended"
expect "one-off invoice" 201 $FINANCE POST /crm/invoices "{\"brand_id\":\"$BRAND\",\"description\":\"Onboarding fee\",\"amount\":100000}"
INV3=$(field id)
expect "void unpaid invoice" 200 $FINANCE POST /crm/invoices/$INV3/void '{}'
expect "renew with invoice" 200 $FINANCE POST /crm/subscriptions/$SUB/renew '{"invoice":true}'

echo "== plan limits and outlets =="
expect "starter plan allows only 1 outlet" 409 $SALES POST /crm/brands/$BRAND/outlets '{"name":"Second","code":"SEC","city":"Pune","state_code":"27"}'
expect "change to the 3-outlet plan" 200 $FINANCE POST /crm/subscriptions/$SUB/change-plan "{\"plan_id\":\"$GROWTH\"}"
expect "second outlet now fits" 201 $SALES POST /crm/brands/$BRAND/outlets '{"name":"Second","code":"SEC","city":"Pune","state_code":"27"}'
OUT2=$(field id)
expect "duplicate outlet code refused" 409 $SALES POST /crm/brands/$BRAND/outlets '{"name":"Third","code":"SEC","city":"Pune","state_code":"27"}'
expect "edit outlet" 200 $SALES PUT /crm/outlets/$OUT2 '{"name":"Second Branch","city":"Mumbai","state_code":"27"}'
expect "bad outlet status" 400 $ADMIN POST /crm/outlets/$OUT2/status '{"status":"gone"}'
expect "suspend outlet" 200 $ADMIN POST /crm/outlets/$OUT2/status '{"status":"suspended","reason":"unpaid"}'
call $SUPPORT GET /crm/brands/$BRAND; has '"status":"suspended"' && ok "support sees outlet suspended" || bad "outlet suspended"
expect "downgrade blocked while 2 outlets are open" 409 $FINANCE POST /crm/subscriptions/$(curl -s $B/api/crm/brands/$BRAND/subscriptions -H "Authorization: Bearer $ADMIN" | sed -E 's/^\[\{"id":"([^"]+)".*/\1/')/change-plan "{\"plan_id\":\"$STARTER\"}"
expect "activate outlet" 200 $ADMIN POST /crm/outlets/$OUT2/status '{"status":"active"}'

echo "== extra users: sold per user on top of the plan, charged =="
cursub() { curl -s $B/api/crm/brands/$BRAND/subscriptions -H "Authorization: Bearer $ADMIN" | sed -E 's/^\[\{"id":"([^"]+)".*/\1/'; }
SUBNOW=$(cursub)
expect "a plan with no extra user price refuses extra users" 409 $FINANCE POST /crm/subscriptions/$SUBNOW/extra-users '{"extra_users":2}'
expect "set the extra user price on the test plan (Rs 50/user/month)" 200 $ADMIN PUT /crm/plans/$PLAN '{"name":"Test Plan 2","price_monthly":12000,"price_yearly":120000,"max_outlets":2,"max_users":5,"extra_user_monthly":5000,"extra_user_yearly":50000,"features":{"qr_ordering":true,"inventory":true}}'
expect "move the restaurant to that plan" 200 $FINANCE POST /crm/subscriptions/$SUBNOW/change-plan "{\"plan_id\":\"$PLAN\"}"
SUBNOW=$(cursub)
expect "preview 3 extra users" 200 $FINANCE POST /crm/subscriptions/$SUBNOW/extra-users '{"extra_users":3,"preview":true}'
has '"charge":15000' && has '"total":17700' && ok "preview: Rs 150 + 18% GST = Rs 177" || bad "preview amount"
call $ADMIN GET /crm/brands/$BRAND/overview
has '"extra":0' && ok "preview saved nothing" || bad "preview must not save"
expect "extra users above 1000 refused" 400 $FINANCE POST /crm/subscriptions/$SUBNOW/extra-users '{"extra_users":1001}'
expect "buy 3 extra users" 200 $FINANCE POST /crm/subscriptions/$SUBNOW/extra-users '{"extra_users":3}'
has '"invoice_id":"[0-9][0-9]*"' && ok "an invoice is created for the new users" || bad "extra users invoice"
XINV=$(field invoice_id)
call $FINANCE GET /crm/invoices/$XINV
has 'extra user(s)' && has '"total":17700' && ok "invoice shows the extra users and GST" || bad "extra users invoice lines"
call $ADMIN GET /crm/brands/$BRAND/overview
has '"extra":3' && has '"allowed":8' && has '"included":5' && ok "limit is now 5 + 3 = 8" || bad "seats after buying"
expect "same number again refused" 400 $FINANCE POST /crm/subscriptions/$SUBNOW/extra-users '{"extra_users":3}'
expect "sales cannot sell extra users" 403 $SALES POST /crm/subscriptions/$SUBNOW/extra-users '{"extra_users":4}'
expect "support cannot sell extra users" 403 $SUPPORT POST /crm/subscriptions/$SUBNOW/extra-users '{"extra_users":4}'
expect "lower to 2 extra users" 200 $FINANCE POST /crm/subscriptions/$SUBNOW/extra-users '{"extra_users":2}'
has '"charge":0' && ok "lowering charges nothing" || bad "lowering charge"
expect "renew with invoice carries the extra users" 200 $FINANCE POST /crm/subscriptions/$SUBNOW/renew '{"invoice":true}'
RINV=$(field invoice_id)
call $FINANCE GET /crm/invoices/$RINV
has '2 extra user(s) x' && has '"total":25960' && ok "renewal = plan 120 + 2 x 50 = 220 + GST = Rs 259.60" || bad "renewal invoice"

echo "== support: reset a restaurant user's password and PIN =="
call $SUPPORT GET /crm/brands/$BRAND/users
OWNID=$(sed -E 's/^\[\{"id":"([^"]+)".*/\1/' "$OUT")
expect "reset password" 200 $SUPPORT POST /crm/restaurant-users/$OWNID/reset '{"kind":"password"}'
NEWPW=$(field temp_secret)
old=$(curl -s -o /dev/null -w "%{http_code}" -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$OEMAIL\",\"password\":\"$OWNPW\",\"app\":\"admin\"}")
new=$(curl -s -o /dev/null -w "%{http_code}" -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$OEMAIL\",\"password\":\"$NEWPW\",\"app\":\"admin\"}")
check "old password stops working" 401 "$old"
check "new temporary password works" 200 "$new"
expect "reset PIN" 200 $SUPPORT POST /crm/restaurant-users/$OWNID/reset '{"kind":"pin"}'
check "PIN is 6 digits" 6 "$(field temp_secret | tr -d '\n' | wc -c | tr -d ' ')"
expect "bad reset kind" 400 $SUPPORT POST /crm/restaurant-users/$OWNID/reset '{"kind":"x"}'

echo "== suspend / activate a brand =="
expect "suspend brand" 200 $ADMIN POST /crm/brands/$BRAND/status '{"is_active":false,"reason":"non payment"}'
call $ADMIN GET "/crm/brands?state=suspended&q=Spice"; has "$BRAND" && ok "suspended filter" || bad "suspended filter"
sus=$(curl -s -o /dev/null -w "%{http_code}" -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$OEMAIL\",\"password\":\"$NEWPW\",\"app\":\"admin\"}")
check "owner of a suspended brand cannot sign in" 403 "$sus"
expect "activate brand" 200 $ADMIN POST /crm/brands/$BRAND/status '{"is_active":true}'

echo "== support tickets =="
expect "ticket needs a subject" 400 $SUPPORT POST /crm/tickets '{"subject":""}'
expect "outlet must belong to brand" 400 $SUPPORT POST /crm/tickets "{\"subject\":\"x\",\"brand_id\":\"$BRAND\",\"outlet_id\":\"$Z\"}"
expect "create ticket" 201 $SUPPORT POST /crm/tickets "{\"subject\":\"Printer not working $RUN\",\"brand_id\":\"$BRAND\",\"outlet_id\":\"$OUTLET\",\"priority\":\"high\"}"
TK=$(field id)
expect "comment" 201 $SUPPORT POST /crm/tickets/$TK/comments '{"body":"Looking into it"}'
expect "assign and progress" 200 $SUPPORT PUT /crm/tickets/$TK "{\"subject\":\"Printer not working $RUN\",\"brand_id\":\"$BRAND\",\"outlet_id\":\"$OUTLET\",\"priority\":\"high\",\"status\":\"in_progress\",\"assigned_to\":\"$(curl -s $B/api/crm/staff-options -H "Authorization: Bearer $ADMIN" | sed -E 's/^\[\{"id":"([^"]+)".*/\1/')\"}"
call $SUPPORT GET /crm/tickets/$TK; has "Looking into it" && has '"status":"in_progress"' && ok "ticket detail with thread" || bad "ticket detail"
expect "filter open tickets" 200 $SUPPORT GET "/crm/tickets?status=active&priority=high&q=Printer"
has "$TK" && ok "ticket filter" || bad "ticket filter"
expect "resolve" 200 $SUPPORT PUT /crm/tickets/$TK "{\"subject\":\"Printer not working $RUN\",\"brand_id\":\"$BRAND\",\"status\":\"resolved\"}"
call $SUPPORT GET /crm/tickets/$TK; has '"resolved_at":"' && ok "resolved_at set" || bad "resolved_at"

echo "== CRM team (super admin only) =="
ME=$(curl -s $B/api/crm/access -H "Authorization: Bearer $ADMIN" | sed -E 's/.*"id":"([^"]+)".*/\1/')
expect "cannot disable yourself" 409 $ADMIN PUT /crm/team/$ME '{"name":"Super Admin","email":"admin@crm.local","role":"super_admin","is_active":false}'
expect "cannot demote yourself" 409 $ADMIN PUT /crm/team/$ME '{"name":"Super Admin","email":"admin@crm.local","role":"sales"}'
expect "duplicate team email" 409 $ADMIN POST /crm/team '{"name":"Dup","email":"admin@crm.local","role":"sales"}'
call $ADMIN GET /crm/team; SUPID=$(grep -o "\"id\":\"[^\"]*\",\"name\":\"Test support\",\"email\":\"${EMAIL[support]}\"" "$OUT" | sed -E 's/"id":"([^"]+)".*/\1/')
[ -n "$SUPID" ] && ok "found support user" || bad "found support user"
expect "reset team password" 200 $ADMIN POST /crm/team/$SUPID/reset-password
TPW=$(field temp_password)
check "new team password works" 200 "$(curl -s -o /dev/null -w '%{http_code}' -X POST $B/api/crm/auth/login -H "$J" -d "{\"email\":\"${EMAIL[support]}\",\"password\":\"$TPW\"}")"
expect "change role to finance" 200 $ADMIN PUT /crm/team/$SUPID "{\"name\":\"Test support\",\"email\":\"${EMAIL[support]}\",\"role\":\"finance\"}"
sleep 6   # permissions are cached for ~5 seconds
denied "old token loses support rights right after the role change" $SUPPORT GET /crm/tickets
expect "change back to support" 200 $ADMIN PUT /crm/team/$SUPID "{\"name\":\"Test support\",\"email\":\"${EMAIL[support]}\",\"role\":\"support\"}"
expect "disable user" 200 $ADMIN PUT /crm/team/$SUPID "{\"name\":\"Test support\",\"email\":\"${EMAIL[support]}\",\"role\":\"support\",\"is_active\":false}"
check "disabled user cannot sign in" 401 "$(curl -s -o /dev/null -w '%{http_code}' -X POST $B/api/crm/auth/login -H "$J" -d "{\"email\":\"${EMAIL[support]}\",\"password\":\"$TPW\"}")"
sleep 6
expect "disabled user's old token stops working" 401 $SUPPORT GET /crm/access
expect "change own password: wrong current" 403 $SALES POST /crm/me/password '{"current_password":"nope","new_password":"NewPass#12345"}'

echo "== audit log =="
call $ADMIN GET "/crm/audit?limit=500"
for a in brand.onboard subscription.assign subscription.extend invoice.create payment.record restaurant_user.reset_password ticket.create team.create plan.create outlet.status brand.suspend lead.create; do
  has "\"action\":\"$a\"" && ok "audit has $a" || bad "audit has $a"
done
expect "audit filter by action" 200 $ADMIN GET "/crm/audit?action=payment&entity=invoice"
has '"action":"payment.record"' && ok "audit filter works" || bad "audit filter"
expect "audit bad date" 400 $ADMIN GET "/crm/audit?from=yesterday"

rm -f "$OUT"
echo
echo "passed: $pass   failed: $fail"
[ $fail -eq 0 ]
