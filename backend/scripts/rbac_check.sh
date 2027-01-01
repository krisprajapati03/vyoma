#!/usr/bin/env bash
: "${SEED_PASSWORD:?set it to the password used with cmd/seed, or run scripts/run_all_checks.sh}"
# Local smoke test for RBAC with FIXED roles and separate apps.
# Needs the API running and `go run ./cmd/seed` done.   Usage: bash scripts/rbac_check.sh
B=${API:-http://localhost:8080}
pass=0; fail=0
J='Content-Type: application/json'

login() { # email password app
  curl -s -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\",\"app\":\"$3\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/'
}
OWNER=$(login owner@demo.local $SEED_PASSWORD admin)
MANAGER=$(login manager@demo.local $SEED_PASSWORD admin)
CASHIER=$(login cashier@demo.local $SEED_PASSWORD pos)
WAITER=$(login waiter@demo.local $SEED_PASSWORD pos)
KITCHEN=$(login kitchen@demo.local $SEED_PASSWORD pos)
WEMAIL="rbac.waiter.$RANDOM$RANDOM@x.com"
OUTLET=$(curl -s $B/api/me -H "Authorization: Bearer $OWNER" | sed -E 's/.*"outlets":\[\{"id":"([^"]+)".*/\1/')

# expect <label> <want-status> <token> <method> <path> [body]
expect() {
  local label=$1 want=$2 tok=$3 method=$4 path=$5 body=$6 got
  if [ -n "$body" ]; then
    got=$(curl -s -o /tmp/rbac_out -w "%{http_code}" -X "$method" "$B/api$path" -H "Authorization: Bearer $tok" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "$body")
  else
    got=$(curl -s -o /tmp/rbac_out -w "%{http_code}" -X "$method" "$B/api$path" -H "Authorization: Bearer $tok" -H "X-Outlet-ID: $OUTLET")
  fi
  if [ "$got" = "$want" ]; then pass=$((pass+1)); echo "  ok    $label ($got)"; else fail=$((fail+1)); echo "  FAIL  $label: wanted $want got $got -> $(head -c 160 /tmp/rbac_out)"; fi
}
field() { sed -E "s/.*\"$1\":\"([^\"]+)\".*/\1/" /tmp/rbac_out; }
login_code() { curl -s -o /dev/null -w "%{http_code}" -X POST $B/api/auth/login -H "$J" -d "$1"; }
check_code() { if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "  ok    $1 ($3)"; else fail=$((fail+1)); echo "  FAIL  $1: wanted $2 got $3"; fi; }

echo "== separate apps: each role can only sign in to its own app =="
check_code "owner   -> admin app" 200 "$(login_code '{"email":"owner@demo.local","password":"'"$SEED_PASSWORD"'","app":"admin"}')"
check_code "manager -> admin app" 200 "$(login_code '{"email":"manager@demo.local","password":"'"$SEED_PASSWORD"'","app":"admin"}')"
check_code "cashier -> pos app"   200 "$(login_code '{"email":"cashier@demo.local","password":"'"$SEED_PASSWORD"'","app":"pos"}')"
check_code "cashier refused in admin app" 403 "$(login_code '{"email":"cashier@demo.local","password":"'"$SEED_PASSWORD"'","app":"admin"}')"
check_code "waiter refused in admin app"  403 "$(login_code '{"email":"waiter@demo.local","password":"'"$SEED_PASSWORD"'","app":"admin"}')"
check_code "kitchen refused in admin app" 403 "$(login_code '{"email":"kitchen@demo.local","password":"'"$SEED_PASSWORD"'","app":"admin"}')"
check_code "owner refused in pos app"     403 "$(login_code '{"email":"owner@demo.local","password":"'"$SEED_PASSWORD"'","app":"pos"}')"
check_code "manager refused in pos app"   403 "$(login_code '{"email":"manager@demo.local","password":"'"$SEED_PASSWORD"'","app":"pos"}')"
check_code "login without app refused"    400 "$(login_code '{"email":"owner@demo.local","password":"'"$SEED_PASSWORD"'"}')"
check_code "owner -> single app (web)" 200 "$(login_code '{"email":"owner@demo.local","password":"'"$SEED_PASSWORD"'","app":"web"}')"
check_code "manager -> single app (web)" 200 "$(login_code '{"email":"manager@demo.local","password":"'"$SEED_PASSWORD"'","app":"web"}')"
check_code "cashier -> single app (web)" 200 "$(login_code '{"email":"cashier@demo.local","password":"'"$SEED_PASSWORD"'","app":"web"}')"
check_code "waiter -> single app (web)" 200 "$(login_code '{"email":"waiter@demo.local","password":"'"$SEED_PASSWORD"'","app":"web"}')"
check_code "kitchen -> single app (web)" 200 "$(login_code '{"email":"kitchen@demo.local","password":"'"$SEED_PASSWORD"'","app":"web"}')"
check_code "unknown app refused"          400 "$(login_code '{"email":"owner@demo.local","password":"'"$SEED_PASSWORD"'","app":"crm"}')"

echo "== the fixed panel of each role =="
for who in OWNER MANAGER CASHIER WAITER KITCHEN; do
  curl -s $B/api/me -H "Authorization: Bearer ${!who}" | grep -o '"panel\.[a-z]*"' | tr '\n' ' ' | sed "s/^/  $who -> /"; echo
done

echo "== owner builds the menu =="
expect "owner creates category" 201 $OWNER POST /categories '{"name":"Rbac Starters","sort_order":1}'; CAT=$(field id)
expect "owner creates item"     201 $OWNER POST /items "{\"category_id\":\"$CAT\",\"name\":\"Rbac Item\",\"food_type\":\"veg\",\"price\":15000}"; ITEM=$(field id)
expect "owner bulk tables"      201 $OWNER POST /tables/bulk '{"prefix":"R","count":2,"seats":4}'

echo "== menu setup is for admins only =="
expect "manager can add category"     201 $MANAGER POST /categories '{"name":"Rbac Mgr Cat"}'
expect "cashier cannot add category"  403 $CASHIER POST /categories '{"name":"x"}'
expect "waiter cannot add item"       403 $WAITER  POST /items "{\"category_id\":\"$CAT\",\"name\":\"x\",\"food_type\":\"veg\",\"price\":1}"
expect "kitchen cannot add table"     403 $KITCHEN POST /tables '{"name":"K1","seats":2}'
expect "cashier cannot list items(admin)" 403 $CASHIER GET /items

echo "== taking orders: menu + tables =="
expect "waiter reads menu"      200 $WAITER  GET /menu
expect "cashier reads menu"     200 $CASHIER GET /menu
expect "owner cannot take orders (no order.create)" 403 $OWNER GET /menu
expect "kitchen cannot read menu" 403 $KITCHEN GET /menu
expect "waiter sees tables"     200 $WAITER  GET /tables
expect "kitchen cannot see tables" 403 $KITCHEN GET /tables

echo "== billing and discounts =="
expect "cashier preview"        200 $CASHIER POST /bills/preview "{\"items\":[{\"item_id\":\"$ITEM\",\"qty\":2}]}"
expect "waiter preview (no disc)" 200 $WAITER POST /bills/preview "{\"items\":[{\"item_id\":\"$ITEM\",\"qty\":2}]}"
expect "waiter cannot discount" 403 $WAITER  POST /bills/preview "{\"items\":[{\"item_id\":\"$ITEM\",\"qty\":1}],\"discount_type\":\"percent\",\"discount_value\":1000}"
expect "cashier may discount"   200 $CASHIER POST /bills/preview "{\"items\":[{\"item_id\":\"$ITEM\",\"qty\":1}],\"discount_type\":\"percent\",\"discount_value\":1000}"
expect "tampered qty rejected"  400 $CASHIER POST /bills/preview "{\"items\":[{\"item_id\":\"$ITEM\",\"qty\":0}]}"
expect "unknown item rejected"  400 $CASHIER POST /bills/preview '{"items":[{"item_id":"999999999","qty":1}]}'

echo "== staff: fixed roles, who may give which =="
expect "owner lists users"      200 $OWNER   GET /users
expect "manager lists users"    200 $MANAGER GET /users
expect "cashier cannot list users" 403 $CASHIER GET /users
expect "waiter cannot list roles"  403 $WAITER  GET /roles
expect "role editing does not exist" 405 $OWNER POST /roles '{"name":"Hack","perms":[]}'
ROLES=$(curl -s $B/api/roles -H "Authorization: Bearer $OWNER")
rid() { echo "$ROLES" | sed -E "s/.*\{\"id\":\"([^\"]+)\",\"code\":\"$1\".*/\1/"; }
OWNER_ROLE=$(rid owner); MANAGER_ROLE=$(rid manager); WAITER_ROLE=$(rid waiter)
expect "cannot create an owner" 403 $OWNER POST /users "{\"name\":\"Fake\",\"email\":\"fake@x.com\",\"password\":\"Passw0rd!!\",\"role_id\":\"$OWNER_ROLE\",\"outlet_ids\":[\"$OUTLET\"]}"
expect "manager cannot create a manager" 403 $MANAGER POST /users "{\"name\":\"M2\",\"email\":\"m2.$RANDOM@x.com\",\"password\":\"Passw0rd!!\",\"role_id\":\"$MANAGER_ROLE\",\"outlet_ids\":[\"$OUTLET\"]}"
expect "owner creates waiter"   201 $OWNER POST /users "{\"name\":\"Rbac Waiter\",\"email\":\"$WEMAIL\",\"pin\":\"4321\",\"role_id\":\"$WAITER_ROLE\",\"outlet_ids\":[\"$OUTLET\"]}"; NEWU=$(field id)
expect "weak PIN rejected"      400 $OWNER POST /users "{\"name\":\"B\",\"pin\":\"12\",\"role_id\":\"$WAITER_ROLE\",\"outlet_ids\":[\"$OUTLET\"]}"
expect "no outlet rejected"     400 $OWNER POST /users "{\"name\":\"B\",\"pin\":\"1234\",\"role_id\":\"$WAITER_ROLE\",\"outlet_ids\":[]}"
SELF=$(curl -s $B/api/me -H "Authorization: Bearer $OWNER" | grep -o '"id":"[^"]*"' | head -1 | cut -d'"' -f4)
expect "owner cannot disable self" 403 $OWNER PUT /users/$SELF "{\"name\":\"Demo Owner\",\"email\":\"owner@demo.local\",\"role_id\":\"$OWNER_ROLE\",\"outlet_ids\":[\"$OUTLET\"],\"is_active\":false}"

echo "== instant effect: disable a user, token stops working at once =="
NEWTOK=$(curl -s -X POST $B/api/auth/pin-login -H "$J" -d "{\"user_id\":\"$NEWU\",\"pin\":\"4321\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/')
expect "new waiter works"       200 $NEWTOK GET /tables
expect "owner disables waiter"  204 $OWNER PUT /users/$NEWU "{\"name\":\"Rbac Waiter\",\"email\":\"$WEMAIL\",\"role_id\":\"$WAITER_ROLE\",\"outlet_ids\":[\"$OUTLET\"],\"is_active\":false}"
sleep 0.2
expect "disabled waiter rejected" 401 $NEWTOK GET /tables

echo "== outlet isolation =="
got=$(curl -s -o /dev/null -w "%{http_code}" $B/api/tables -H "Authorization: Bearer $WAITER" -H "X-Outlet-ID: 999999999")
check_code "foreign outlet blocked" 403 "$got"

echo
echo "passed=$pass failed=$fail"
[ $fail -eq 0 ]
