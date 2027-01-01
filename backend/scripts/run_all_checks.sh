#!/usr/bin/env bash
# Runs every API check suite, each against a FRESH database (pos_test) and its own server on :8090.
# Your demo data in the `pos` database is never touched.
#   Needs: Docker container pos_postgres running, Go installed.      Usage: bash scripts/run_all_checks.sh
cd "$(dirname "$0")/.." || exit 1
export PATH="/c/Program Files/Go/bin:$PATH"

PORT=8090
DB=pos_test
export PGDB=$DB
# throw-away secrets, new on every run (nothing fixed is kept in the code)
rnd() { head -c 24 /dev/urandom | base64 | tr -dc 'A-Za-z0-9'; }
export SEED_PASSWORD="T$(rnd)" JWT_SECRET="$(rnd)$(rnd)" APP_ENV=local HTTP_ADDR=":$PORT" API="http://localhost:$PORT"
export DATABASE_URL="postgres://pos:pos_local_pass@localhost:5433/$DB?sslmode=disable"
# backend/.env may hold the real Neon URLs. Migrations use DATABASE_URL_UNPOOLED, so pin it to the test DB,
# otherwise the test server would run migrations on the REAL database.
export DATABASE_URL_UNPOOLED="$DATABASE_URL"
# the check scripts keep photos in the test database, never in the real Cloudinary account
export CLOUDINARY_CLOUD_NAME= CLOUDINARY_API_KEY= CLOUDINARY_API_SECRET=
# lead-capture route of the CRM check (the server and the script both read this)
export MARKETING_SERVICE_TOKEN="test-$(rnd)"
# the pay-first QR check starts a fake Razorpay here: no real account, no real money
export RAZORPAY_API_URL=http://localhost:8099

go build -o bin/server.exe ./cmd/server || exit 1

stop() {
  local pid
  pid=$(netstat -ano | grep ":$PORT " | grep LISTENING | awk '{print $5}' | head -1)
  [ -n "$pid" ] && taskkill //PID "$pid" //F >/dev/null 2>&1
  sleep 1
}
fresh() {
  stop
  docker exec pos_postgres psql -U pos -d postgres -q -c "DROP DATABASE IF EXISTS $DB" -c "CREATE DATABASE $DB" >/dev/null 2>&1
  (./bin/server.exe > /tmp/api_test.log 2>&1 &)
  for _ in $(seq 1 30); do curl -s "$API/health" >/dev/null 2>&1 && break; sleep 1; done
  go run ./cmd/seed >/dev/null 2>&1
}

bad=0
for s in ${@:-rbac orders prepaid features inventory hr reports crm plans bill_resequencing}; do
  fresh
  if [ "$s" = reports ]; then
    docker exec -i pos_postgres psql -U pos -d $DB -q -v ON_ERROR_STOP=1 < scripts/reports_fixtures.sql >/dev/null 2>&1
  fi
  echo "=== $s"
  out=$(timeout 400 bash "scripts/${s}_check.sh" 2>&1)
  echo "$out" | grep -E "FAIL|passed[:=]|failed[:=]" | head -12
  echo "$out" | grep -qE "failed[:=] *0" || bad=1
done
stop
echo
[ $bad -eq 0 ] && echo "ALL SUITES PASSED" || echo "SOME SUITES FAILED"
exit $bad
