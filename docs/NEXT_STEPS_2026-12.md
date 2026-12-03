# Galav POS: audit, competitor research and next steps (1 Dec 2026)

Sources: our own code audit (read-only), and web research. Anything marked *unverified* could not be confirmed.

## 1. Status
- Done and pushed: sizes/add-ons, discount role limit, loyalty points, WhatsApp bill link, thermal print agent (commit fa762dd, migrations 37-41 on Neon).
- Done, NOT pushed yet: QR menu photos + how-to guide (fe10372), Cloudinary storage per restaurant (64f77f0). Migration 42 not on Neon yet.
- Before pushing: set CLOUDINARY_CLOUD_NAME / CLOUDINARY_API_KEY / CLOUDINARY_API_SECRET on Render, and rotate the Cloudinary secret (it was pasted in chat).

## 2. Audit: top 10 must-fix
1. **No refund / credit note for a paid bill.** Only unpaid bills can be voided (orders_http.go:391, :623). GST needs credit notes; points and stock cannot be restored. Build an owner/manager "reverse bill" flow.
2. **Queries cannot use indexes.** About 500 places compare `id::text=$1` / `outlet_id::text=$1` (bills.go:227,366,641; reports/*.go). Use `id=$1::uuid`. Start with orders, bills, order_items, kots, reports.
3. **Duplicate orders on bad Wi-Fi.** shared/api/client.js:84-90 re-sends POSTs after network errors; orders.Send has no idempotency key. Send a client request id and dedupe on the server.
4. **4-digit staff PIN can be brute-forced** (auth/handler.go:86, in-memory per user+IP). Add a per-user lockout stored in the DB, require 6 digits.
5. **No CI, and no Go tests on money paths** (Pay, GenerateBill, Redeem, QR). Add GitHub Actions: go vet, go test, check scripts on a Postgres service, npm build.
6. **After-paid hook failures are only logged** (bills.go:468): stock or points can silently drift. Add a hook_failures table with retry, plus error monitoring.
7. **Render free plan + in-memory state** (rate limiters, SSE hub, tickets). Stay on one instance; use an always-on plan for live customers.
8. **Public bill link rate limit can be spoofed** (share.go:83 trusts X-Forwarded-For). Use auth.ClientIP; add link expiry/revoke.
9. **QR table PIN can be guessed by rotating IPs** (qr.go:380). Count wrong PINs per session; a correct PIN activates the guest without approval.
10. **Reports ignore loyalty_amount**, so subtotal - discount + tax does not match the total. Make `expected_total` mandatory in Pay (bills.go:395) and re-check loyalty at pay time.

Medium: refresh token in localStorage; CORS missing X-Outlet-ID; SSE not cut when a user is disabled; missing indexes (payments.bill_id, bills(outlet_id, paid_at), orders(outlet_id, created_at)); customer phone numbers stored without consent, delete or export (DPDP); no backup/restore document; large files (OrderScreen.vue 839 lines, qr.go 739).

Solid: every route has a permission middleware; tenant scoping looks right (no IDOR found); no SQL injection; money in paise; bill + payment + points in one transaction; secrets not in git; Cloudinary folder chosen server-side.

## 3. Competitors (prices mostly unverified, INR unless stated)
| Product | Price | Notes |
|---|---|---|
| Petpooja | Official page in USD: $1,600-$2,000 per outlet per year; G2 $50-$135 per month; blogs Rs 3,000-12,000 per month | Swiggy/Zomato/ONDC, inventory, payroll, QR, loyalty. Complaints: slow at peak, support, paid add-ons |
| Restroworks (Posist) | Quote only | Chains, cloud kitchens, strongest support rating |
| DotPe / LimeTray / Torqus | Blogs: Rs 2,000-12,000 per month | Online ordering, WhatsApp, aggregator hub |
| UrbanPiper | About $119 per location per month | Swiggy/Zomato orders pushed into the POS |
| Toast / Square | $69 / $0-$149 per month | Bundled with payments |

Market band: Rs 3,000-12,000 per outlet per month. Competitors sell aggregator, QR ordering and payroll as paid add-ons, so our module system fits.

## 4. India rules that touch a POS (some unverified)
- GST: standalone restaurants 5% without ITC; keep the rate configurable; keep a service-charge toggle.
- FSSAI licence number on the bill (already printed).
- E-invoicing only for B2B above Rs 5 crore turnover: not needed now.
- UPI MDR rules: sources conflict (unverified). Use a licensed gateway (Razorpay/Cashfree/PhonePe).
- DPDP Act: core duties from about May 2027. Add consent checkbox, purpose text, opt-out, delete/export, consent log. Have a lawyer review.
- WhatsApp Business API: paid per delivered template (bill link about Rs 0.13-0.25, marketing about Rs 0.86); marketing needs opt-in.

## 5. Plan
**Phase 0 (this week): safety**
1. Push commits after Render env vars + secret rotation.
2. Fix `id::text` queries and add missing indexes.
3. Idempotency key on order send; retry only safe calls.
4. PIN lockouts (staff and QR), share-link rate limit.
5. CI + Pay/Redeem Go tests.
6. Loyalty in reports, mandatory expected_total, hook_failures table.
7. Backup/restore document, error monitoring.

**Phase 1 (2-4 weeks): daily needs**
1. Refund / credit note.
2. Offline mode (billing + KOT queue and sync).
3. Online payment in QR ordering.
4. Kitchen printer routing per category; KOT hold/transfer.
5. Split bill per table.

**Phase 2 (1-3 months): paid modules**
1. Swiggy/Zomato/ONDC via an aggregator hub (module idea: Rs 500-1,500 per outlet per month).
2. Tally/accounting export, purchase/vendor ledger.
3. Coupons, happy hours, QR feedback (Google review push).
4. WhatsApp marketing (with DPDP consent), reservations, captain mode, Hindi/Gujarati UI, menu Excel import.

**Later:** native mobile apps, GST e-invoicing (large chains only).

## 6. Recommendation
Finish Phase 0 before adding features: the index fix, idempotency, backups and CI matter most as Galav's data grows. Then take Refund/credit note and Offline mode first, because they build trust.
