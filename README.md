# Vyoma (restaurant POS SaaS, India)

Go + PostgreSQL + three Vue 3 PWA apps. Single-outlet and multi-outlet/franchise, managed from our own CRM.

```
backend/         Go API (chi, pgx, golang-migrate): auth, orders, KOT, billing, QR, inventory, HR, reports, CRM
apps/pos/        Restaurant app (owner, manager, cashier, waiter, kitchen)  http://localhost:5173
apps/crm/        CRM app     (our sales / support team)     http://localhost:5175
apps/qr/         Customer QR menu (public)                  http://localhost:5176
shared/          code shared by all apps: ONE-FILE color palette, UI parts, API client, base styles
deploy/          docker-compose (PostgreSQL on port 5433)
docs/            ENGINEERING_GUIDE.md (rules and conventions)
```

The restaurant app is one app: the screens a person sees come from their role. CRM and QR stay separate (own code,
login, session and deploy). The apps only share `shared/`.

## Run locally

1. PostgreSQL (Docker Desktop must be running). Uses port **5433** so it never clashes with a local Postgres.
   ```
   docker compose -f deploy/docker-compose.yml up -d
   ```
2. Backend
   ```
   cd backend
   copy .env.example .env      # then set JWT_SECRET to any 16+ character text
   go run ./cmd/seed           # demo users (local only; needs SEED_PASSWORD, see "Demo logins")
   go run ./cmd/server         # applies migrations, serves :8080
   ```
3. Frontends (from the project root, once: `npm install`)
   ```
   npm run dev:pos      # 5173  (open on a phone too: http://<pc-ip>:5173)
   npm run dev:crm      # 5175
   npm run dev:qr       # 5176
   ```

## Demo logins (local only)

No password is written in the code. Choose one when you seed a **local** database (the seed refuses any other):

```
cd backend
$env:SEED_PASSWORD = '<at least 10 characters>'   # PowerShell; optional: $env:SEED_PIN
go run ./cmd/seed
```

It creates `owner@`, `manager@`, `cashier@`, `waiter@`, `kitchen@demo.local` and the CRM super admin `admin@crm.local`.

All restaurant roles use the same sign-in page; each one lands on its own screens. CRM users sign in only to the CRM.

## Roles are FIXED

The same five roles for every restaurant; owners cannot edit them (see `backend/migrations/000001_core.up.sql`).
Owner and manager get the admin screens; cashier, waiter and kitchen get their own panel. The server re-checks permissions
from the database on every request.

## How a restaurant works day to day

1. **Owner** sets up once: Outlet & GST, Categories, Menu items, Tables, Staff. Until at least one category,
   item and table exist, staff cannot take orders.
2. **Cashier / waiter** pick a **table first**, then the menu appears. *Send KOT* goes live to the kitchen.
3. **Kitchen** sees tickets live (new, cooking, ready). A ready ticket alerts the waiter, who marks it served.
4. **Bill and pay (cashier)**: GST bill on the total, discount (if allowed), cash / UPI / card or split. Needs an open cash shift.
5. **Customers can order by QR**: staff approve the table, then approve each order. Payment ends the session.
6. **Manager** reviews Orders, voids with a reason, runs Reports, Stock, Expenses, Staff attendance. **Owner** also does Payroll.

## Items sold by weight (peda, sweets)

In Admin → Menu items choose **Sold by: By weight** and enter the price **per 1 Kg**. At billing the cashier taps the item
and gives a weight (100 g, 250 g, 500 g or any grams) or an amount ("₹100 worth"). The bill, kitchen ticket and receipt show
the grams. The line amount is stored in `order_items.unit_price` (quantity stays 1) so every total and report keeps working;
`weight_g` and `rate_per_kg` keep what was ordered. Customers on the QR menu cannot order these (they are asked to call staff).

## Deploy on Vercel

One Vercel project each for `apps/pos` (restaurant app), `apps/crm` and `apps/qr` (set as *Root Directory*). The backend
URL is not in the code: each project reads it from its environment variables, at build time (`shared/vite/vercel-output.mjs`). Redeploy after
changing a variable.

| Project | Variable | Value |
|---|---|---|
| all three | `API_URL` (required, the build fails without it) | backend URL, no `/api` at the end |
| restaurant app | `VITE_QR_BASE_URL` | public URL of the QR app (used in table QR codes) |
| CRM | `VITE_APP_URL` | public URL of the restaurant app (login link in the welcome message) |

## CRM "forgot password" email

Set on the **backend** host (not Vercel). Email goes through [Brevo](https://www.brevo.com); verify `MAIL_FROM` there as a sender.

| Variable | Value |
|---|---|
| `BREVO_API_KEY` | Brevo API key |
| `MAIL_FROM` | the verified sender address |
| `CRM_URL` | public URL of the CRM app (used in the link) |
| `CRM_ADMIN_RESET_EMAIL` | optional: super admin links go to this address instead of the login email |

Without the first two, the local server prints the link in its log; online it answers "not set up".

## Tests (API must be running)

```
bash backend/scripts/rbac_check.sh        # roles, apps, permissions
bash backend/scripts/orders_check.sh      # orders, KOT, bills, payments, shifts, QR security, live stream
bash backend/scripts/inventory_check.sh   # stock, purchases, recipes
bash backend/scripts/hr_check.sh          # expenses, employees, attendance, payroll
bash backend/scripts/reports_check.sh     # reports (uses its own fixtures)
bash backend/scripts/crm_check.sh         # CRM
cd backend && go test ./...
```

## Colors

Edit **only** `shared/theme/palette.js`. All apps, the PWA manifests and the app icons read from it.
Do not write color codes anywhere else.

## Tax

GST is applied at **bill level** (outlet setting), not per item. Prices and tax are always calculated on the server.
Money is always integer paise.
