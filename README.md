# Online POS (SaaS for restaurants, India)

Go + PostgreSQL + four separate Vue 3 PWA apps. Single-outlet and multi-outlet/franchise, managed from our own CRM.

```
backend/         Go API (chi, pgx, golang-migrate): auth, orders, KOT, billing, QR, inventory, HR, reports, CRM
apps/admin/      Admin app   (owner + manager)             http://localhost:5174
apps/pos/        POS PWA     (cashier, waiter, kitchen)     http://localhost:5173
apps/crm/        CRM app     (our sales / support team)     http://localhost:5175
apps/qr/         Customer QR menu (public)                  http://localhost:5176
shared/          code shared by all apps: ONE-FILE color palette, UI parts, API client, base styles
deploy/          docker-compose (PostgreSQL on port 5433)
docs/            ENGINEERING_GUIDE.md (rules and conventions)
```

The apps are separate: own code, own login, own session, own deploy. They only share `shared/`.

## Run locally

1. PostgreSQL (Docker Desktop must be running). Uses port **5433** so it never clashes with a local Postgres.
   ```
   docker compose -f deploy/docker-compose.yml up -d
   ```
2. Backend
   ```
   cd backend
   copy .env.example .env      # then set JWT_SECRET to any 16+ character text
   go run ./cmd/seed           # demo users (local only)
   go run ./cmd/server         # applies migrations, serves :8080
   ```
3. Frontends (from the project root, once: `npm install`)
   ```
   npm run dev:admin    # 5174
   npm run dev:pos      # 5173  (open on a phone too: http://<pc-ip>:5173)
   npm run dev:crm      # 5175
   npm run dev:qr       # 5176
   ```

## Logins (`go run ./cmd/seed`)

| Who | Email | Password | Signs in at |
|---|---|---|---|
| Owner | owner@demo.local | Owner@12345 | Admin app |
| Manager | manager@demo.local | Manager@12345 | Admin app |
| Cashier | cashier@demo.local | Cashier@12345 | POS app |
| Waiter | waiter@demo.local | Waiter@12345 | POS app |
| Kitchen | kitchen@demo.local | Kitchen@12345 | POS app |
| CRM super admin | admin@crm.local | Admin@12345 | CRM app |

Each role can only sign in to its own app (the server refuses the wrong one).

## Roles are FIXED

The same five roles for every restaurant; owners cannot edit them (see `backend/migrations/000004_fixed_roles.up.sql`).
Owner and manager use the Admin app; cashier, waiter and kitchen use the POS app. The server re-checks permissions
from the database on every request.

## How a restaurant works day to day

1. **Owner (Admin app)** sets up once: Outlet & GST, Categories, Menu items, Tables, Staff. Until at least one category,
   item and table exist, staff cannot take orders.
2. **Cashier / waiter (POS app)** pick a **table first**, then the menu appears. *Send KOT* goes live to the kitchen.
3. **Kitchen** sees tickets live (new, cooking, ready). A ready ticket alerts the waiter, who marks it served.
4. **Bill and pay (cashier)**: GST bill on the total, discount (if allowed), cash / UPI / card or split. Needs an open cash shift.
5. **Customers can order by QR**: staff approve the table, then approve each order. Payment ends the session.
6. **Manager** reviews Orders, voids with a reason, runs Reports, Stock, Expenses, Staff attendance. **Owner** also does Payroll.

## Items sold by weight (peda, sweets)

In Admin → Menu items choose **Sold by: By weight** and enter the price **per 1 Kg**. At billing the cashier taps the item
and gives a weight (100 g, 250 g, 500 g or any grams) or an amount ("₹100 worth"). The bill, kitchen ticket and receipt show
the grams. The line amount is stored in `order_items.unit_price` (quantity stays 1) so every total and report keeps working;
`weight_g` and `rate_per_kg` keep what was ordered. Customers on the QR menu cannot order these (they are asked to call staff).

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
