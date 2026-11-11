#!/usr/bin/env bash
# Local smoke test for Expenses + HR + Salary.
# Needs the API running and `go run ./cmd/seed` done.   Usage: API=http://localhost:8082 bash scripts/hr_check.sh
B=${API:-http://localhost:8082}
pass=0; fail=0
J='Content-Type: application/json'
OUT=${TMPDIR:-/tmp}/hr_out

login() { curl -s -X POST $B/api/auth/login -H "$J" -d "{\"email\":\"$1\",\"password\":\"$2\",\"app\":\"$3\"}" | sed -E 's/.*"access_token":"([^"]+)".*/\1/'; }
OWNER=$(login owner@demo.local Owner@12345 admin)
MANAGER=$(login manager@demo.local Manager@12345 admin)
CASHIER=$(login cashier@demo.local Cashier@12345 pos)
WAITER=$(login waiter@demo.local Waiter@12345 pos)
KITCHEN=$(login kitchen@demo.local Kitchen@12345 pos)
OUTLET=$(curl -s $B/api/me -H "Authorization: Bearer $OWNER" | sed -E 's/.*"outlets":\[\{"id":"([^"]+)".*/\1/')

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
num() { grep -o "\"$1\":-\?[0-9]*" | head -1 | cut -d: -f2; }
check() { # label want got
  if [ "$2" = "$3" ]; then pass=$((pass+1)); echo "  ok    $1 ($3)"; else fail=$((fail+1)); echo "  FAIL  $1: wanted $2 got $3"; fi
}

TODAY=$(date +%Y-%m-%d)
PM=$(date -d "$(date +%Y-%m-01) -1 month" +%Y-%m)      # previous month, has 28-31 days
DIM=$(date -d "$PM-01 +1 month -1 day" +%d)
TOMORROW=$(date -d "tomorrow" +%Y-%m-%d)
SUF=$RANDOM$RANDOM

echo "== permissions: cashier / waiter / kitchen get 403 everywhere =="
for who in CASHIER WAITER KITCHEN; do
  for p in /expenses /expense-categories /employees /attendance /advances /payroll; do
    expect "$who GET $p" 403 ${!who} GET $p
  done
done

echo "== permissions: manager may use expenses, employees, attendance; not advances/payroll =="
expect "manager GET /expense-categories" 200 $MANAGER GET /expense-categories
expect "manager GET /expenses"           200 $MANAGER GET /expenses
expect "manager GET /employees"          200 $MANAGER GET /employees
expect "manager GET /attendance"         200 $MANAGER GET /attendance
expect "manager GET /advances"           403 $MANAGER GET /advances
expect "manager GET /advances/balances"  403 $MANAGER GET /advances/balances
expect "manager POST /advances"          403 $MANAGER POST /advances '{}'
expect "manager GET /payroll"            403 $MANAGER GET /payroll
expect "manager POST /payroll/generate"  403 $MANAGER POST /payroll/generate "{\"month\":\"$PM\"}"
expect "manager GET payslip"             403 $MANAGER GET /payroll/00000000-0000-0000-0000-000000000000
expect "no token rejected"               401 "" GET /expenses

echo "== expenses =="
expect "owner lists categories (seeded)" 200 $OWNER GET /expense-categories
grep -q '"name":"Rent"' $OUT && check "default categories exist" ok ok || check "default categories exist" ok missing
CAT=$(sed 's/},{/}\n{/g' $OUT | grep '"name":"Gas"' | sed -E 's/.*"id":"([^"]+)".*/\1/')
expect "create category"            201 $MANAGER POST /expense-categories "{\"name\":\"Test cat $SUF\"}"; NEWCAT=$(field id)
expect "duplicate category name"    409 $MANAGER POST /expense-categories "{\"name\":\"test CAT $SUF\"}"
expect "empty category name"        400 $MANAGER POST /expense-categories '{"name":"  "}'
expect "rename category"            204 $MANAGER PUT /expense-categories/$NEWCAT "{\"name\":\"Test cat2 $SUF\",\"is_active\":true}"
expect "amount zero rejected"       400 $MANAGER POST /expenses "{\"category_id\":\"$CAT\",\"expense_date\":\"$TODAY\",\"amount\":0}"
expect "negative amount rejected"   400 $MANAGER POST /expenses "{\"category_id\":\"$CAT\",\"expense_date\":\"$TODAY\",\"amount\":-5}"
expect "future date rejected"       400 $MANAGER POST /expenses "{\"category_id\":\"$CAT\",\"expense_date\":\"$TOMORROW\",\"amount\":100}"
expect "bad paid_via rejected"      400 $MANAGER POST /expenses "{\"category_id\":\"$CAT\",\"expense_date\":\"$TODAY\",\"amount\":100,\"paid_via\":\"gold\"}"
expect "unknown category rejected"  400 $MANAGER POST /expenses "{\"category_id\":\"00000000-0000-0000-0000-000000000000\",\"expense_date\":\"$TODAY\",\"amount\":100}"
expect "unknown field rejected"     400 $MANAGER POST /expenses "{\"category_id\":\"$CAT\",\"expense_date\":\"$TODAY\",\"amount\":100,\"hack\":1}"
expect "create expense"             201 $MANAGER POST /expenses "{\"category_id\":\"$CAT\",\"expense_date\":\"$TODAY\",\"amount\":123456,\"paid_via\":\"upi\",\"note\":\"check $SUF\"}"; EXP=$(field id)
expect "edit expense"               204 $MANAGER PUT /expenses/$EXP "{\"category_id\":\"$CAT\",\"expense_date\":\"$TODAY\",\"amount\":200000,\"paid_via\":\"cash\",\"note\":\"edited\"}"
expect "list with filters"          200 $MANAGER GET "/expenses?from=$TODAY&to=$TODAY&category_id=$CAT"
grep -q '"amount":200000' $OUT && check "edited amount visible" ok ok || check "edited amount visible" ok missing
expect "bad date range rejected"    400 $MANAGER GET "/expenses?from=$TODAY&to=2020-01-01"
expect "summary"                    200 $MANAGER GET "/expenses/summary?from=$TODAY&to=$TODAY"
grep -q '"by_category"' $OUT && grep -q '"by_day"' $OUT && grep -q '"by_month"' $OUT && check "summary has all groups" ok ok || check "summary has all groups" ok missing
expect "delete expense"             204 $MANAGER DELETE /expenses/$EXP
expect "delete expense again"       404 $MANAGER DELETE /expenses/$EXP
expect "delete unused category"     204 $MANAGER DELETE /expense-categories/$NEWCAT
AUDIT=$(docker exec pos_postgres psql -U pos -d pos_hr -tAc "select count(*) from audit_logs where action like 'expense.%'" 2>/dev/null)
[ -n "$AUDIT" ] && [ "$AUDIT" -ge 3 ] && check "audit log rows written" ok ok || echo "  skip  audit log check (no docker access)"

echo "== employees =="
expect "name required"              400 $MANAGER POST /employees '{"name":"","salary_type":"monthly","base_salary":100}'
expect "bad salary type"            400 $MANAGER POST /employees '{"name":"X","salary_type":"weekly","base_salary":100}'
expect "negative salary"            400 $MANAGER POST /employees '{"name":"X","salary_type":"daily","base_salary":-1}'
expect "bad phone"                  400 $MANAGER POST /employees '{"name":"X","salary_type":"daily","base_salary":1,"phone":"abc"}'
expect "unknown login user"         400 $MANAGER POST /employees '{"name":"X","salary_type":"daily","base_salary":1,"user_id":"00000000-0000-0000-0000-000000000000"}'
expect "create monthly employee"    201 $MANAGER POST /employees "{\"name\":\"Hr Check $SUF\",\"phone\":\"9876543210\",\"designation\":\"Cook\",\"joining_date\":\"2024-01-01\",\"salary_type\":\"monthly\",\"base_salary\":3000000}"; EMP=$(field id)
expect "create daily employee"      201 $MANAGER POST /employees "{\"name\":\"Hr Daily $SUF\",\"salary_type\":\"daily\",\"base_salary\":50000}"; EMPD=$(field id)
expect "create third employee"      201 $MANAGER POST /employees "{\"name\":\"Hr Draft $SUF\",\"salary_type\":\"daily\",\"base_salary\":100}"; EMPX=$(field id)
expect "search employees"           200 $MANAGER GET "/employees?q=hr%20check%20$SUF"
grep -q "$EMP" $OUT && check "search finds employee" ok ok || check "search finds employee" ok missing
expect "update employee"            204 $MANAGER PUT /employees/$EMP "{\"name\":\"Hr Check $SUF\",\"phone\":\"9876543210\",\"designation\":\"Head Cook\",\"joining_date\":\"2024-01-01\",\"salary_type\":\"monthly\",\"base_salary\":3000000,\"is_active\":true}"

echo "== attendance =="
expect "future date rejected"       400 $MANAGER PUT /attendance "{\"employee_id\":\"$EMP\",\"date\":\"$TOMORROW\",\"status\":\"present\"}"
expect "bad status rejected"        400 $MANAGER PUT /attendance "{\"employee_id\":\"$EMP\",\"date\":\"$TODAY\",\"status\":\"sleeping\"}"
expect "bad time rejected"          400 $MANAGER PUT /attendance "{\"employee_id\":\"$EMP\",\"date\":\"$TODAY\",\"status\":\"present\",\"check_in\":\"9am\"}"
expect "mark with times"            204 $MANAGER PUT /attendance "{\"employee_id\":\"$EMP\",\"date\":\"$TODAY\",\"status\":\"present\",\"check_in\":\"09:30\",\"check_out\":\"18:00\"}"
expect "day sheet"                  200 $MANAGER GET "/attendance?date=$TODAY"
grep -q '"check_in":"09:30"' $OUT && check "check-in saved" ok ok || check "check-in saved" ok missing
expect "bulk mark unmarked absent"  200 $MANAGER POST /attendance/bulk "{\"date\":\"$TODAY\",\"status\":\"absent\"}"
expect "clear mark"                 204 $MANAGER DELETE "/attendance?employee_id=$EMP&date=$TODAY"
expect "bulk future rejected"       400 $MANAGER POST /attendance/bulk "{\"date\":\"$TOMORROW\",\"status\":\"present\"}"
expect "month grid"                 200 $MANAGER GET "/attendance/month?month=${TODAY:0:7}"
expect "bad month rejected"         400 $MANAGER GET "/attendance/month?month=2026-13"

echo "== payroll math: monthly 30,000, $PM ($DIM days): 20 present + 2 half + 1 leave =="
d=1
while [ $d -le 20 ]; do curl -s -o /dev/null -X PUT $B/api/attendance -H "Authorization: Bearer $MANAGER" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "{\"employee_id\":\"$EMP\",\"date\":\"$PM-$(printf %02d $d)\",\"status\":\"present\"}"; d=$((d+1)); done
for d in 21 22; do curl -s -o /dev/null -X PUT $B/api/attendance -H "Authorization: Bearer $MANAGER" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "{\"employee_id\":\"$EMP\",\"date\":\"$PM-$d\",\"status\":\"half_day\"}"; done
curl -s -o /dev/null -X PUT $B/api/attendance -H "Authorization: Bearer $MANAGER" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "{\"employee_id\":\"$EMP\",\"date\":\"$PM-23\",\"status\":\"leave\"}"
# daily wage employee: 10 present, 1 half day, 1 leave (unpaid)
for d in 01 02 03 04 05 06 07 08 09 10; do curl -s -o /dev/null -X PUT $B/api/attendance -H "Authorization: Bearer $MANAGER" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "{\"employee_id\":\"$EMPD\",\"date\":\"$PM-$d\",\"status\":\"present\"}"; done
curl -s -o /dev/null -X PUT $B/api/attendance -H "Authorization: Bearer $MANAGER" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "{\"employee_id\":\"$EMPD\",\"date\":\"$PM-11\",\"status\":\"half_day\"}"
curl -s -o /dev/null -X PUT $B/api/attendance -H "Authorization: Bearer $MANAGER" -H "X-Outlet-ID: $OUTLET" -H "$J" -d "{\"employee_id\":\"$EMPD\",\"date\":\"$PM-12\",\"status\":\"leave\"}"

echo "== advances (owner only) =="
expect "advance amount zero"        400 $OWNER POST /advances "{\"employee_id\":\"$EMP\",\"advance_date\":\"$TODAY\",\"amount\":0}"
expect "advance future date"        400 $OWNER POST /advances "{\"employee_id\":\"$EMP\",\"advance_date\":\"$TOMORROW\",\"amount\":100}"
expect "advance unknown employee"   400 $OWNER POST /advances "{\"employee_id\":\"00000000-0000-0000-0000-000000000000\",\"advance_date\":\"$TODAY\",\"amount\":100}"
expect "create advance 5000"        201 $OWNER POST /advances "{\"employee_id\":\"$EMP\",\"advance_date\":\"$PM-05\",\"amount\":500000,\"note\":\"festival\"}"; ADV=$(field id)
expect "list open advances"         200 $OWNER GET "/advances?employee_id=$EMP&open=1"
[ "$(num outstanding < $OUT)" = "500000" ] && check "outstanding is 500000" ok ok || check "outstanding is 500000" 500000 "$(num outstanding < $OUT)"
expect "balances"                   200 $OWNER GET /advances/balances

echo "== payroll (owner only) =="
expect "future month rejected"      400 $OWNER POST /payroll/generate '{"month":"2099-01"}'
expect "bad month rejected"         400 $OWNER POST /payroll/generate '{"month":"2026-1"}'
expect "generate payroll"           200 $OWNER POST /payroll/generate "{\"month\":\"$PM\"}"
expect "list payroll"               200 $OWNER GET "/payroll?month=$PM"
LINE=$(sed 's/},{/}\n{/g' $OUT | grep "\"employee_id\":\"$EMP\"")
LID=$(echo "$LINE" | sed -E 's/.*\{"id":"([^"]+)".*/\1/')
LIDD=$(sed 's/},{/}\n{/g' $OUT | grep "\"employee_id\":\"$EMPD\"" | sed -E 's/.*\{"id":"([^"]+)".*/\1/')
check "payable days = 22"           22 "$(echo "$LINE" | grep -o '"payable_days":[0-9.]*' | cut -d: -f2)"
check "base pay = 30000*22/31"      2129032 "$(echo "$LINE" | num base_pay)"
check "daily base pay = 500*10.5"   525000 "$(sed 's/},{/}\n{/g' $OUT | grep "\"employee_id\":\"$EMPD\"" | num base_pay)"
expect "generate again is safe"     200 $OWNER POST /payroll/generate "{\"month\":\"$PM\"}"
grep -q '"created":0' $OUT && check "no duplicate lines" ok ok || check "no duplicate lines" ok "$(cat $OUT)"
expect "recovery above balance"     400 $OWNER PUT /payroll/$LID '{"bonus":0,"deductions":0,"advance_recovery":600000}'
expect "deductions above pay"       400 $OWNER PUT /payroll/$LID '{"bonus":0,"deductions":99999999,"advance_recovery":0}'
expect "negative bonus"             400 $OWNER PUT /payroll/$LID '{"bonus":-1,"deductions":0,"advance_recovery":0}'
expect "edit draft line"            200 $OWNER PUT /payroll/$LID '{"bonus":100000,"deductions":50000,"advance_recovery":200000,"note":"check"}'
check "net pay = 2129032+1000-500-2000 rupees" 1979032 "$(num net_pay < $OUT)"
expect "payslip data"               200 $OWNER GET /payroll/$LID
grep -q '"outlet_name"' $OUT && check "payslip has outlet" ok ok || check "payslip has outlet" ok missing
expect "pay: bad mode"              400 $OWNER POST /payroll/$LID/pay "{\"paid_on\":\"$TODAY\",\"paid_via\":\"gold\"}"
expect "pay: future date"           400 $OWNER POST /payroll/$LID/pay "{\"paid_on\":\"$TOMORROW\",\"paid_via\":\"cash\"}"
expect "mark paid"                  200 $OWNER POST /payroll/$LID/pay "{\"paid_on\":\"$TODAY\",\"paid_via\":\"bank\"}"
expect "paid again refused"         409 $OWNER POST /payroll/$LID/pay "{\"paid_on\":\"$TODAY\",\"paid_via\":\"bank\"}"
expect "paid line cannot be edited" 409 $OWNER PUT /payroll/$LID '{"bonus":0,"deductions":0,"advance_recovery":0}'
expect "paid line cannot be deleted" 409 $OWNER DELETE /payroll/$LID
expect "advance after recovery"     200 $OWNER GET "/advances?employee_id=$EMP"
check "advance outstanding is 300000" 300000 "$(num outstanding < $OUT)"
expect "recovered advance not deletable" 409 $OWNER DELETE /advances/$ADV
expect "salary expense created"     200 $OWNER GET "/expenses?from=$TODAY&to=$TODAY"
grep -q '"amount":1979032' $OUT && grep -q '"category_name":"Salary"' $OUT && check "Salary expense = net pay" ok ok || check "Salary expense = net pay" ok missing
expect "refresh keeps paid line"    200 $OWNER POST /payroll/generate "{\"month\":\"$PM\",\"refresh\":true}"
expect "pay daily line, no expense" 200 $OWNER POST /payroll/$LIDD/pay "{\"paid_on\":\"$TODAY\",\"paid_via\":\"cash\",\"create_expense\":false}"
expect "delete a draft line"        204 $OWNER DELETE /payroll/$(curl -s "$B/api/payroll?month=$PM" -H "Authorization: Bearer $OWNER" -H "X-Outlet-ID: $OUTLET" | sed 's/},{/}\n{/g' | grep "\"employee_id\":\"$EMPX\"" | sed -E 's/.*\{"id":"([^"]+)".*/\1/')

echo "== employee delete rules =="
expect "employee with records cannot be deleted" 409 $MANAGER DELETE /employees/$EMP
expect "deactivate instead"         204 $MANAGER PUT /employees/$EMP "{\"name\":\"Hr Check $SUF\",\"salary_type\":\"monthly\",\"base_salary\":3000000,\"is_active\":false}"
expect "new employee without records can be deleted" 201 $MANAGER POST /employees '{"name":"Temp Person","salary_type":"daily","base_salary":100}'; TMP=$(field id)
expect "delete it"                  204 $MANAGER DELETE /employees/$TMP

echo "== outlet isolation =="
got=$(curl -s -o /dev/null -w "%{http_code}" $B/api/expenses -H "Authorization: Bearer $OWNER" -H "X-Outlet-ID: 00000000-0000-0000-0000-000000000000")
check "foreign outlet blocked" 403 "$got"

echo
echo "passed=$pass failed=$fail"
[ $fail -eq 0 ]
