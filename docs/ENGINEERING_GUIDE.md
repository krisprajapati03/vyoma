# Engineering guide (read this before touching code)

SaaS POS for Indian restaurants. Go API + PostgreSQL + several separate Vue 3 PWA apps.

```
backend/            Go API (module github.com/crew/online-pos/backend)
  cmd/server/         main.go + routes_<module>.go  (one register function per module)
  internal/           auth, catalog, staff, billing, httpx, hooks, ...  one package per module
  migrations/         NNNNNN_name.up.sql / .down.sql   (golang-migrate, applied on server start)
apps/admin/         Admin app (owner + manager)        port 5174   login: app="admin"
apps/pos/           POS PWA (cashier, waiter, kitchen)  port 5173   login: app="pos"
apps/crm/           CRM app (our own sales/support team) port 5175  login: /api/crm/auth/login
apps/qr/            Customer QR menu (public)           port 5176
shared/             code shared by all apps: theme/palette.js, ui/*.vue, api/client.js, styles/base.css ...
```

The apps are SEPARATE: separate code, separate login, separate session, separate deploy. They only share `shared/`.

## Hard rules

1. **Colors**: black / gray / white only. Every color lives in `shared/theme/palette.js`. NEVER write a color
   code (#hex, rgb(), hsl()) anywhere else. In CSS use `var(--c-text)`, `var(--c-surface)`, `var(--c-primary)` ...
   (see `shared/theme/palette.js` for the token names, camelCase becomes `--c-kebab-case`).
   Show state with text, weight, borders and shapes, not hue.
2. **Responsive + PWA**: every screen must work on a 390px phone and on desktop. No sideways page scroll.
   Buttons at least 40px tall. Use the existing building blocks: `.page`, `.card`, `.list`, `.list-row`, `.btn`,
   `.input`, `.field`, `.form-grid`, `.badge`, `.chip`, `Modal.vue` (bottom sheet on phones), `ConfirmModal.vue`.
   Read `shared/styles/base.css` and one or two existing views (`apps/admin/src/views/ItemsView.vue`,
   `TablesView.vue`, `StaffView.vue`) and copy their style.
3. **Money** is always integer **paise** (bigint). Convert only for display (`@shared/api/money`: `formatINR`,
   `toPaise`, `toRupees`). Quantities of stock use `numeric(14,3)`.
4. **Never trust the browser**: validate every field on the server, check ownership of every id
   (`brand_id` / `outlet_id` must match the signed-in user), return clean 4xx errors with plain-English messages.
5. **RBAC is FIXED** (same for every restaurant, owners cannot edit it). Use `auth.Perm("x.y")` / `auth.AnyPerm(...)`.
   Do not add roles or edit `role_permissions`. Permissions that exist:
   `panel.admin|pos|waiter|kitchen, order.create, order.void, discount.apply, bill.generate, bill.reprint,
   kitchen.view, qr.approve, table.view, table.manage, menu.manage, staff.manage, settings.manage, report.view,
   inventory.manage, expense.manage, hr.manage, salary.manage, shift.manage, order.cancel, customer.manage`.
   Who has what: owner = all admin ones incl. `salary.manage` + `settings.manage`; manager = admin app minus
   `salary.manage`/`settings.manage`; cashier = pos; waiter = waiter; kitchen = kitchen. Owner and manager open the
   Admin app only.
6. **Outlets**: everything operational belongs to ONE outlet. Handlers behind `auth.Outlet()` get the outlet with
   `auth.OutletID(r.Context())` (validated against the user). Brand-wide data uses `auth.FromContext(r.Context()).BrandID`.
7. **Every mutation that matters** should write a row to `audit_logs` (brand_id, outlet_id, user_id, action, entity,
   entity_id, meta).
8. No new third-party dependencies (Go or npm) unless truly unavoidable; if you add one, say so in your report.
   Charts: draw with inline SVG / CSS using palette variables (no chart library).
9. Plain English UI text. The product owner reads Hinglish but the UI is English.

## Go conventions (copy `backend/internal/catalog/*.go` and `backend/internal/staff/staff.go`)

- One package per module: `type Handler struct{ DB *pgxpool.Pool }`, `func New(db) *Handler`, methods are handlers.
- JSON helpers in `internal/httpx`: `httpx.JSON`, `httpx.Error`, `httpx.Fail(w, err)` (maps DB errors),
  `httpx.Decode` (rejects unknown fields), `httpx.ID(w, r, "id")` (validated id path param), `httpx.IsID`.
- Ids are bigint in the database but travel as strings in the API ("12"). Select them with `id::text`, and compare with
  `id=$1::bigint` (never `id::text=$1`: that cannot use the index). Always write the schema in a query: `pos.orders`,
  never `orders`. Use transactions for multi-row writes.
- Routes are registered in `cmd/server/routes_<module>.go` inside the register function you own. The router you get is
  already authenticated and (for outlet modules) outlet-scoped. Example:
  `r.With(auth.Perm("inventory.manage")).Get("/stock/materials", h.ListMaterials)`
- Run `gofmt -w`, `go vet ./...`, `go build ./...` before you finish. Add Go tests for pure logic.
- After a paid bill the core calls `hooks.AfterPaid` functions inside the payment transaction (see
  `internal/hooks`). A module appends its function in its register function.

## Features added later (read before touching them)

- **Sizes + add-ons**: `item_variants` (full price per size), `modifier_groups`/`modifiers` (brand-wide, ticked per item).
  `order_items.unit_price` is ONE piece **including** size and add-ons (`modifiers_total` stays 0), so `qty * unit_price`
  is the line total everywhere. Validation lives in `orders.resolveOptions` (used by staff and QR orders alike).
- **Discount limit**: `outlets.cashier_max_discount_bp / manager_max_discount_bp`, owner unlimited, checked in `GenerateBill`.
- **Loyalty** (`internal/loyalty`, plan module `loyalty`, permission `customer.manage`): customers are per brand (mobile number);
  points are redeemed inside the payment transaction (`loyalty.Redeem`) and earned by the `hooks.AfterPaid` hook.
  A redemption is a separate bill line (`bills.loyalty_points / loyalty_amount`), not part of `discount_amount`.
- **WhatsApp bill**: `POST /bills/{id}/share` makes a secret link, `GET /api/public/bill/{token}` is a server-made read-only page.
- **Thermal printing**: `backend/cmd/printagent` (a small exe on the counter PC) + `shared/print/*` (ESC/POS built in the browser).
  Settings are per computer (localStorage), edited in POS > printer icon.

## Database

- Local Postgres runs in Docker: container `pos_postgres`, host port **5433**, user `pos`, password `pos_local_pass`.
  The shared dev database `pos` and API port 8080 belong to the integrator: **do not use them**.
- Create your OWN database and run your OWN API instance:
  ```
  docker exec pos_postgres psql -U pos -d postgres -c "CREATE DATABASE pos_<yourmodule>"
  export DATABASE_URL="postgres://pos:pos_local_pass@localhost:5433/pos_<yourmodule>?sslmode=disable"
  export JWT_SECRET="local-dev-secret-please-change-0123456789" APP_ENV=local HTTP_ADDR=:<yourport>
  cd backend && go run ./cmd/seed && go run ./cmd/server        # migrations apply automatically
  ```
  (Go is at `C:\Program Files\Go\bin`; add it to PATH in Git Bash: `export PATH="/c/Program Files/Go/bin:$PATH"`.)
- Database layout: one schema per module (core, crm, catalog, pos, qr, notify, inventory, finance, hr, loyalty), nothing
  in `public`. A new module gets its own schema. Table names are short because the schema already says the module:
  `pos.orders`, `inventory.materials`, `crm.invoices`.
- Migrations: only create files inside the number range you were given (`NNNNNN_name.up.sql` + `.down.sql`).
  Ids are `bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY` (never uuid). A per-outlet table carries
  `outlet_id bigint NOT NULL REFERENCES core.outlets(id)`. Also use `timestamptz`, `bigint` paise, `created_at/updated_at`
  (trigger function `core.set_updated_at()`). Anything shown in a public link needs its own long random token column,
  because ids are guessable (1, 2, 3): see `catalog.dining_tables.qr_token` and `pos.bills.share_token`.
- Existing tables you may read (see `backend/migrations/`): core.brands, core.outlets, core.users, core.user_outlets, core.roles,
  catalog.categories, catalog.items, catalog.areas, catalog.dining_tables, pos.orders, pos.order_items, pos.kots,
  pos.bills, pos.payments, pos.shifts, notify.notifications ...
  Do not alter them; ask the integrator in your report if you need a change.
- Business dates are India time: use `AT TIME ZONE 'Asia/Kolkata'` when grouping by day.

## Seed logins (after `go run ./cmd/seed`)

| who | email | password | app |
|---|---|---|---|
| owner | owner@demo.local | Owner@12345 | admin |
| manager | manager@demo.local | Manager@12345 | admin |
| cashier | cashier@demo.local | Cashier@12345 | pos |
| waiter | waiter@demo.local | Waiter@12345 | pos |
| kitchen | kitchen@demo.local | Kitchen@12345 | pos |
| CRM super admin | admin@crm.local | Admin@12345 | /api/crm/auth/login |

Login: `POST /api/auth/login {"email","password","app":"admin"|"pos"}` returns `access_token`. Send
`Authorization: Bearer <token>` and `X-Outlet-ID: <outlet id>` (the id is in `GET /api/me` -> outlets[0].id).

## Frontend conventions

- Admin app extension points (so modules never edit shared files): `apps/admin/src/modules/<module>.js` exports
  `{ routes: [...], nav: [...] }`; views live in `apps/admin/src/views/<module>/`. Routes are children of the admin
  layout, paths have no `/admin` prefix. Menu entry: `{ to: '/stock', label: 'Stock', perm: 'inventory.manage', group: 'Back office' }`
  (groups: `Operations`, `Setup`, `Back office`, `Insights`).
- Use `api()` from `@shared/api/client` (adds token + outlet header, refreshes the token), toast from
  `@shared/stores/toast`, `useAuth` from `@/stores/auth` (`auth.can('perm')`, `auth.outlet`, `auth.me`).
- Always show loading, empty and error states. Disable buttons while saving. Confirm destructive actions with ConfirmModal.
- Build check: `cd apps/<app> && npm run build`. To try it live against your own API:
  `API_URL=http://localhost:<yourapiport> npx vite --port <yourfrontendport>` inside the app folder.
- A headless browser check is welcome: Edge is at `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`
  (use `puppeteer-core`, install it OUTSIDE the project, in your scratchpad folder).

## Done means

Backend builds and vets clean; your API check script (`backend/scripts/<module>_check.sh`, curl based, prints
ok/FAIL like `rbac_check.sh`) passes against your own database; every endpoint is permission-guarded and validated;
the frontend builds; screens work at 390px and 1280px; no color codes outside the palette file.

## Menu photos (Cloudinary)

- Photos live on Cloudinary in one folder PER RESTAURANT: `pos/<restaurant-name>-<first 8 of brand id>/items/<item id>`
  (`internal/cloudinary`). The folder is chosen by the server from the signed-in user, never from the request.
- Env vars (backend/.env locally, Render environment in production): `CLOUDINARY_CLOUD_NAME`, `CLOUDINARY_API_KEY`,
  `CLOUDINARY_API_SECRET`. The secret is never committed and never sent to a browser; uploads are signed on the server.
- Without these vars (local dev, `run_all_checks.sh` blanks them) photos are kept in the database (`item_images.data`).

## CRM lead flow (migration 10, Dec 2026)
- Stages: new, contacted, demo, demo_done (sales sets them) -> trial, trial_expired, paid, not_renewed (follow the restaurant's subscription) and lost (needs a reason). `lifecycle.go` syncs them right after every subscription/payment change and every hour (`RunLifecycle`, started in main.go). No cron gate on the DB name.
- Calls and follow-ups: `crm.lead_activities` (kind, outcome, talk time, optional reminder). A first call moves new -> contacted, outcome demo_booked -> demo. `GET /crm/reminders` = overdue + due today.
- One phone = one lead: `crm.norm_phone()` (SQL) strips +91/0/spaces; a create with a known phone becomes a re-enquiry (`duplicate:true`), a lost lead is reopened. Creates are serialised per phone with an advisory lock (no DB unique index because old data may hold duplicates).
- Source + UTM on every lead. `POST /api/marketing/leads/capture` (header X-Service-Token = MARKETING_SERVICE_TOKEN, server-to-server only, 60/min per IP, off when the token is empty) creates unowned hot leads and can do nothing else.
- Owner: manual only; every change is in `crm.lead_owner_history` and on the timeline; sales can claim an unowned lead.
- Delete is soft (`deleted_at`); every lead query must keep `deleted_at IS NULL`.
- Reports (`reports.view`; `reports.all` = super admin sees everybody): /crm/reports/agents, /sources, /call-attempts.
