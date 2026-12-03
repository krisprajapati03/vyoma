-- Reports test fixtures (idempotent). Run against YOUR reports database, after `go run ./cmd/seed`:
--   docker exec -i pos_postgres psql -U pos -d pos_reports -v ON_ERROR_STOP=1 < backend/scripts/reports_fixtures.sql
-- Everything created here is tagged (orders.notes='fx', invoice 'FX/..', names 'FX ..', fixed shift ids)
-- so re-running first removes the old fixture rows. Paid bills live on 2026-10-01..03 (IST), one a few days
-- before (previous-period comparison) and one "today" bill. Expected numbers are in scripts/reports_check.sh.

BEGIN;

-- ---- cleanup
DELETE FROM pos.payments WHERE bill_id IN (SELECT id FROM pos.bills WHERE invoice_no LIKE 'FX/%');
DELETE FROM pos.bills WHERE invoice_no LIKE 'FX/%';
DELETE FROM pos.orders WHERE notes = 'fx';
DELETE FROM pos.shifts WHERE id IN (9000001,9000002,9000003);
DELETE FROM catalog.items WHERE name LIKE 'FX %';
DELETE FROM catalog.categories WHERE name LIKE 'FX %';
DELETE FROM finance.expenses WHERE note = 'fx';
DELETE FROM finance.expense_categories WHERE name LIKE 'FX %';

-- ---- menu
INSERT INTO catalog.categories (brand_id, name) SELECT brand_id, c FROM core.outlets o, (VALUES ('FX Starters'),('FX Mains'),('FX Beverages')) v(c) WHERE o.code='MAIN';
INSERT INTO catalog.items (brand_id, category_id, name, price, outside_gst)
SELECT o.brand_id, (SELECT id FROM catalog.categories WHERE name=v.cat AND brand_id=o.brand_id), v.n, v.p, v.og
FROM core.outlets o, (VALUES ('FX Paneer Tikka','FX Starters',25000,false),('FX Dal Makhani','FX Mains',30000,false),
                        ('FX Cold Coffee','FX Beverages',15000,false),('FX Beer','FX Beverages',20000,true)) v(n,cat,p,og)
WHERE o.code='MAIN';
-- an item sold by weight (price per kg), used only by the August bills below so no October number changes
INSERT INTO catalog.items (brand_id, category_id, name, price, sold_by)
SELECT o.brand_id, (SELECT id FROM catalog.categories WHERE name='FX Mains' AND brand_id=o.brand_id), 'FX Peda', 52000, 'weight'
FROM core.outlets o WHERE o.code='MAIN';

-- ---- shifts (A and B closed, C still open)
INSERT INTO pos.shifts (id, outlet_id, opened_by, opening_cash, closed_by, closing_cash, opened_at, closed_at) OVERRIDING SYSTEM VALUE
SELECT 9000001, o.id, (SELECT id FROM core.users WHERE email='cashier@demo.local'), 200000,
       (SELECT id FROM core.users WHERE email='cashier@demo.local'), 299500,
       timestamp '2026-10-01 09:00' AT TIME ZONE 'Asia/Kolkata', timestamp '2026-10-01 23:45' AT TIME ZONE 'Asia/Kolkata'
FROM core.outlets o WHERE o.code='MAIN';
INSERT INTO pos.shifts (id, outlet_id, opened_by, opening_cash, closed_by, closing_cash, opened_at, closed_at) OVERRIDING SYSTEM VALUE
SELECT 9000002, o.id, (SELECT id FROM core.users WHERE email='manager@demo.local'), 100000,
       (SELECT id FROM core.users WHERE email='manager@demo.local'), 141000,
       timestamp '2026-10-02 09:00' AT TIME ZONE 'Asia/Kolkata', timestamp '2026-10-02 23:00' AT TIME ZONE 'Asia/Kolkata'
FROM core.outlets o WHERE o.code='MAIN';
INSERT INTO pos.shifts (id, outlet_id, opened_by, opening_cash, opened_at) OVERRIDING SYSTEM VALUE
SELECT 9000003, o.id, (SELECT id FROM core.users WHERE email='cashier@demo.local'), 50000,
       timestamp '2026-10-03 10:00' AT TIME ZONE 'Asia/Kolkata'
FROM core.outlets o WHERE o.code='MAIN';

-- ---- helper: one order + its lines + bill + payments
CREATE FUNCTION pg_temp.fx_bill(
  n int, paid_ist timestamp, creator text, biller text, bstatus text, dtype text, tmode text, gst int,
  lines jsonb, subtotal bigint, disc_type text, disc_val bigint, disc bigint, disc_by text, svc bigint,
  taxable bigint, cg bigint, sg bigint, nongst bigint, rnd bigint, total bigint, pays jsonb, shift bigint
) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  o bigint; oid bigint; bid bigint; l jsonb; p jsonb; it catalog.items%ROWTYPE; ts timestamptz := paid_ist AT TIME ZONE 'Asia/Kolkata';
  ostatus text := CASE bstatus WHEN 'paid' THEN 'paid' WHEN 'unpaid' THEN 'billed' ELSE 'cancelled' END;
BEGIN
  SELECT id INTO o FROM core.outlets WHERE code='MAIN';
  INSERT INTO pos.orders (outlet_id, order_no, order_date, order_type, status, created_by, notes, created_at)
  VALUES (o, 900+n, paid_ist::date, 'dine_in', ostatus, (SELECT id FROM core.users WHERE email=creator), 'fx', ts) RETURNING id INTO oid;
  FOR l IN SELECT * FROM jsonb_array_elements(lines) LOOP
    SELECT * INTO it FROM catalog.items WHERE name = l->>'n';
    INSERT INTO pos.order_items (order_id, item_id, name, unit_price, quantity, outside_gst, status)
    VALUES (oid, it.id, it.name, it.price, (l->>'q')::int, it.outside_gst, COALESCE(l->>'s','active'));
  END LOOP;
  INSERT INTO pos.bills (order_id, outlet_id, invoice_no, document_type, tax_mode, gst_rate_bp, price_mode, service_charge_bp,
      subtotal, discount_type, discount_value, discount_amount, service_charge, taxable_value, cgst, sgst, non_gst_amount, round_off,
      grand_total, status, generated_by, discount_by, created_at, paid_at)
  VALUES (oid, o, 'FX/'||lpad(n::text,3,'0'), dtype, tmode, gst, 'exclusive', CASE WHEN svc>0 THEN 1000 ELSE 0 END,
      subtotal, NULLIF(disc_type,''), disc_val, disc, svc, taxable, cg, sg, nongst, rnd, total, bstatus,
      (SELECT id FROM core.users WHERE email=biller), (SELECT id FROM core.users WHERE email=disc_by), ts,
      CASE WHEN bstatus='paid' THEN ts END) RETURNING id INTO bid;
  IF pays IS NOT NULL THEN
    FOR p IN SELECT * FROM jsonb_array_elements(pays) LOOP
      INSERT INTO pos.payments (bill_id, outlet_id, method, amount, shift_id, received_by, created_at)
      VALUES (bid, o, p->>'m', (p->>'a')::bigint, shift, (SELECT id FROM core.users WHERE email=biller), ts);
    END LOOP;
  END IF;
END $$;

\set A 9000001
\set B 9000002
\set C 9000003

-- n, paid(IST), creator, biller, status, doctype, taxmode, gst_bp, lines, subtotal, disc_type, disc_val, disc, disc_by, svc, taxable, cgst, sgst, nongst, roundoff, total, payments, shift
SELECT pg_temp.fx_bill(1,'2026-10-01 12:30','waiter@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Paneer Tikka","q":2},{"n":"FX Cold Coffee","q":1}]',65000,'',0,0,NULL,0,65000,1625,1625,0,50,68300,'[{"m":"cash","a":68300}]',:A);
SELECT pg_temp.fx_bill(2,'2026-10-01 13:15','waiter@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Dal Makhani","q":2},{"n":"FX Paneer Tikka","q":1},{"n":"FX Cold Coffee","q":1,"s":"void"}]',85000,'percent',1000,8500,'manager@demo.local',0,76500,1912,1913,0,-25,80300,
  '[{"m":"upi","a":50000},{"m":"card","a":30300}]',:'A');
SELECT pg_temp.fx_bill(3,'2026-10-01 23:30','cashier@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Cold Coffee","q":2}]',30000,'',0,0,NULL,0,30000,750,750,0,0,31500,'[{"m":"cash","a":31500}]',:'A');
SELECT pg_temp.fx_bill(4,'2026-10-02 00:10','waiter@demo.local','manager@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Paneer Tikka","q":1},{"n":"FX Dal Makhani","q":1}]',55000,'',0,0,NULL,0,55000,1375,1375,0,50,57800,'[{"m":"upi","a":57800}]',:B);
SELECT pg_temp.fx_bill(5,'2026-10-02 14:00','cashier@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',1800,
  '[{"n":"FX Dal Makhani","q":1},{"n":"FX Beer","q":2}]',70000,'',0,0,NULL,0,30000,2700,2700,40000,0,75400,
  '[{"m":"cash","a":40000},{"m":"upi","a":35400}]',:'B');
SELECT pg_temp.fx_bill(6,'2026-10-03 19:00','cashier@demo.local','cashier@demo.local','paid','bill_of_supply','composition',0,
  '[{"n":"FX Paneer Tikka","q":2},{"n":"FX Dal Makhani","q":1}]',80000,'flat',5000,5000,'owner@demo.local',0,75000,0,0,0,0,75000,'[{"m":"cash","a":75000}]',:C);
SELECT pg_temp.fx_bill(7,'2026-10-03 20:00','manager@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Paneer Tikka","q":4}]',100000,'',0,0,NULL,10000,110000,2750,2750,0,0,115500,'[{"m":"card","a":115500}]',NULL);
-- not sales: unpaid and void bills
SELECT pg_temp.fx_bill(8,'2026-10-03 21:00','cashier@demo.local','cashier@demo.local','unpaid','tax_invoice','regular_gst',500,
  '[{"n":"FX Dal Makhani","q":3}]',90000,'',0,0,NULL,0,90000,2250,2250,0,-500,99500,NULL,NULL);
SELECT pg_temp.fx_bill(9,'2026-10-03 21:30','cashier@demo.local','cashier@demo.local','void','tax_invoice','regular_gst',500,
  '[{"n":"FX Dal Makhani","q":1}]',30000,'',0,0,NULL,0,30000,750,750,0,0,31500,NULL,NULL);
-- previous period (3 days before 10-01)
SELECT pg_temp.fx_bill(10,'2026-09-29 12:00','cashier@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Paneer Tikka","q":1}]',25000,'',0,0,NULL,0,25000,625,625,0,50,26300,'[{"m":"cash","a":26300}]',NULL);
-- today (IST) so /reports/today has data
SELECT pg_temp.fx_bill(11,(now() AT TIME ZONE 'Asia/Kolkata')::timestamp,'cashier@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Cold Coffee","q":1}]',15000,'',0,0,NULL,0,15000,375,375,0,50,15800,'[{"m":"cash","a":15800}]',NULL);
-- items sold by weight (August): 250 g, 500 g (+2 coffees), and an OLD line from before the item was "by weight" (2 whole units = 2 kg)
SELECT pg_temp.fx_bill(12,'2026-08-12 11:00','cashier@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Peda","q":1}]',13000,'',0,0,NULL,0,13000,325,325,0,50,13700,'[{"m":"cash","a":13700}]',NULL);
UPDATE pos.order_items SET unit_price=13000, weight_g=250, rate_per_kg=52000
 WHERE name='FX Peda' AND order_id=(SELECT id FROM pos.orders WHERE order_no=912 AND notes='fx');
SELECT pg_temp.fx_bill(13,'2026-08-13 11:00','cashier@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Peda","q":1},{"n":"FX Cold Coffee","q":2}]',56000,'',0,0,NULL,0,56000,1400,1400,0,0,58800,'[{"m":"cash","a":58800}]',NULL);
UPDATE pos.order_items SET unit_price=26000, weight_g=500, rate_per_kg=52000
 WHERE name='FX Peda' AND order_id=(SELECT id FROM pos.orders WHERE order_no=913 AND notes='fx');
SELECT pg_temp.fx_bill(14,'2026-08-14 11:00','cashier@demo.local','cashier@demo.local','paid','tax_invoice','regular_gst',500,
  '[{"n":"FX Peda","q":2}]',104000,'',0,0,NULL,0,104000,2600,2600,0,0,109200,'[{"m":"upi","a":109200}]',NULL);

-- one order still open today (open orders = this one + the billed order of unpaid bill 8)
INSERT INTO pos.orders (outlet_id, order_no, order_date, order_type, status, notes)
SELECT id, 999, (now() AT TIME ZONE 'Asia/Kolkata')::date, 'takeaway', 'open', 'fx' FROM core.outlets WHERE code='MAIN';

-- ---- expenses
INSERT INTO finance.expense_categories (outlet_id, name) SELECT id, v FROM core.outlets, (VALUES ('FX Rent'),('FX Vegetables')) x(v) WHERE code='MAIN';
INSERT INTO finance.expenses (outlet_id, category_id, expense_date, amount, paid_via, note)
SELECT o.id, (SELECT id FROM finance.expense_categories WHERE name=v.c AND outlet_id=o.id), v.d::date, v.a, 'cash', 'fx'
FROM core.outlets o, (VALUES ('FX Rent','2026-10-01',100000),('FX Vegetables','2026-10-02',20000),('FX Vegetables','2026-10-03',15000),('FX Rent','2026-09-15',99999)) v(c,d,a)
WHERE o.code='MAIN';

COMMIT;
