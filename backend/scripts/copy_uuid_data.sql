-- =====================================================================
-- ONE-TIME DATA COPY: old database (uuid ids, everything in "public")  ->  new schemas (bigint ids)
--
-- Run it in the SAME database that still has the old tables in "public" AND the new schemas
-- (core, crm, catalog, pos, ...). The new schemas appear when the new server starts once, or when you run
-- backend/migrations/*.up.sql by hand. The old tables are only READ, never changed or dropped.
--
--   psql "$DATABASE_URL_UNPOOLED" -v ON_ERROR_STOP=1 -f backend/scripts/copy_uuid_data.sql
--
-- Safe to run again: it first empties the new data tables (not the 5 roles / permissions) and copies fresh.
-- Run it again right before you switch the API, so orders taken in between are not lost.
--
-- How ids are converted: every old uuid gets the next bigint (1, 2, 3 ...) in the order the rows were created.
-- The pairs are kept in public._idmap while the script runs. Because a uuid is unique across ALL tables, one
-- map is enough to fix every foreign key. The map is dropped at the end.
--
-- Not copied (temporary data): login refresh tokens (everybody signs in again) and in-app notifications.
-- Old tables that do not exist yet in an older database (loyalty, item photos ...) are skipped.
-- =====================================================================

BEGIN;

DO $copy$
DECLARE
  -- old table (public) -> new table, in an order where every parent comes before its children
  spec text[][] := ARRAY[
    ['crm_users',            'crm.users'],
    ['leads',                'crm.leads'],
    ['plans',                'crm.plans'],
    ['module_prices',        'crm.module_prices'],
    ['crm_lead_notes',       'crm.lead_notes'],
    ['brands',               'core.brands'],
    ['outlets',              'core.outlets'],
    ['users',                'core.users'],
    ['user_outlets',         'core.user_outlets'],
    ['outlet_allowed_ips',   'core.outlet_allowed_ips'],
    ['audit_logs',           'core.audit_logs'],
    ['subscriptions',        'crm.subscriptions'],
    ['crm_invoice_seq',      'crm.invoice_seq'],
    ['crm_invoices',         'crm.invoices'],
    ['crm_invoice_lines',    'crm.invoice_lines'],
    ['crm_payments',         'crm.payments'],
    ['crm_tickets',          'crm.tickets'],
    ['crm_ticket_comments',  'crm.ticket_comments'],
    ['crm_audit_logs',       'crm.audit_logs'],
    ['categories',           'catalog.categories'],
    ['items',                'catalog.items'],
    ['item_images',          'catalog.item_images'],
    ['item_variants',        'catalog.item_variants'],
    ['modifier_groups',      'catalog.modifier_groups'],
    ['modifiers',            'catalog.modifiers'],
    ['item_modifier_groups', 'catalog.item_modifier_groups'],
    ['outlet_items',         'catalog.outlet_items'],
    ['areas',                'catalog.areas'],
    ['dining_tables',        'catalog.dining_tables'],
    ['customers',            'loyalty.customers'],
    ['orders',               'pos.orders'],
    ['order_counters',       'pos.order_counters'],
    ['kot_counters',         'pos.kot_counters'],
    ['invoice_counters',     'pos.invoice_counters'],
    ['table_sessions',       'qr.table_sessions'],
    ['device_sessions',      'qr.device_sessions'],
    ['kots',                 'pos.kots'],
    ['order_items',          'pos.order_items'],
    ['bills',                'pos.bills'],
    ['shifts',               'pos.shifts'],
    ['payments',             'pos.payments'],
    ['loyalty_ledger',       'loyalty.ledger'],
    ['inv_materials',        'inventory.materials'],
    ['inv_suppliers',        'inventory.suppliers'],
    ['inv_purchases',        'inventory.purchases'],
    ['inv_purchase_lines',   'inventory.purchase_lines'],
    ['inv_movements',        'inventory.movements'],
    ['inv_recipe_lines',     'inventory.recipe_lines'],
    ['expense_categories',   'finance.expense_categories'],
    ['expenses',             'finance.expenses'],
    ['employees',            'hr.employees'],
    ['attendance',           'hr.attendance'],
    ['salary_advances',      'hr.salary_advances'],
    ['payroll_lines',        'hr.payroll_lines']
  ];
  i int; old_t text; new_t text; new_schema text; new_name text;
  has_created boolean; order_by text;
  cols text; sel text; col record; n bigint;
BEGIN
  IF to_regclass('public.brands') IS NULL THEN
    RAISE EXCEPTION 'old tables not found in public: run this in the database that still has them';
  END IF;
  IF to_regclass('core.brands') IS NULL THEN
    RAISE EXCEPTION 'new schemas not found: start the new server once (it runs the migrations), then run this';
  END IF;

  -- ---- 1. empty the new data tables (the roles / permissions seeded by migration 1 stay)
  TRUNCATE
    crm.users, crm.plans, crm.module_prices, core.brands, core.users, core.audit_logs,
    notify.notifications, core.refresh_tokens
    RESTART IDENTITY CASCADE;
  -- CASCADE above reaches every table that points at these; the keyless counters need an explicit pass
  TRUNCATE pos.order_counters, pos.kot_counters, pos.invoice_counters, crm.invoice_seq;

  -- ---- 2. the id map: old uuid -> new bigint
  DROP TABLE IF EXISTS public._idmap;
  CREATE TABLE public._idmap (old uuid PRIMARY KEY, new bigint NOT NULL, tbl text NOT NULL);

  FOR i IN 1 .. array_length(spec, 1) LOOP
    old_t := spec[i][1];
    CONTINUE WHEN to_regclass('public.' || old_t) IS NULL;
    CONTINUE WHEN NOT EXISTS (SELECT 1 FROM information_schema.columns
                              WHERE table_schema='public' AND table_name=old_t AND column_name='id' AND data_type='uuid');
    SELECT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema='public' AND table_name=old_t AND column_name='created_at') INTO has_created;
    order_by := CASE WHEN old_t = 'crm_tickets' THEN 'ticket_no'   -- ticket numbers T-1, T-2 stay the same
                     WHEN has_created THEN 'created_at, id' ELSE 'id' END;
    EXECUTE format(
      'INSERT INTO public._idmap (old, new, tbl)
       SELECT id, row_number() OVER (ORDER BY %s), %L FROM public.%I', order_by, old_t, old_t);
  END LOOP;

  -- roles are not copied: the 5 fixed roles already exist, point the old role ids at them by code
  INSERT INTO public._idmap (old, new, tbl)
  SELECT r.id, n.id, 'roles' FROM public.roles r JOIN core.roles n ON n.code = r.code;

  -- ---- 3. copy table by table; every uuid column is translated through the map
  FOR i IN 1 .. array_length(spec, 1) LOOP
    old_t := spec[i][1];
    new_t := spec[i][2];
    new_schema := split_part(new_t, '.', 1);
    new_name   := split_part(new_t, '.', 2);
    CONTINUE WHEN to_regclass('public.' || old_t) IS NULL;

    cols := ''; sel := '';
    FOR col IN
      SELECT nc.column_name AS name, oc.data_type AS old_type
      FROM information_schema.columns nc
      JOIN information_schema.columns oc
        ON oc.table_schema = 'public' AND oc.table_name = old_t AND oc.column_name = nc.column_name
      WHERE nc.table_schema = new_schema AND nc.table_name = new_name
      ORDER BY nc.ordinal_position
    LOOP
      cols := cols || CASE WHEN cols = '' THEN '' ELSE ', ' END || format('%I', col.name);
      sel  := sel  || CASE WHEN sel  = '' THEN '' ELSE ', ' END ||
        CASE
          WHEN col.old_type = 'uuid' THEN
            format('(SELECT m.new FROM public._idmap m WHERE m.old = s.%I)', col.name)
          -- audit trail: entity_id is free text that often holds an old uuid; show the new id instead
          WHEN col.name = 'entity_id' THEN
            format('COALESCE((SELECT m.new::text FROM public._idmap m WHERE m.old::text = s.%I), s.%I)', col.name, col.name)
          ELSE format('s.%I', col.name)
        END;
    END LOOP;

    EXECUTE format('INSERT INTO %s (%s) OVERRIDING SYSTEM VALUE SELECT %s FROM public.%I s', new_t, cols, sel, old_t);
    GET DIAGNOSTICS n = ROW_COUNT;
    RAISE NOTICE '% -> %: % rows', old_t, new_t, n;
  END LOOP;

  -- ---- 4. every identity counter continues after the highest copied id
  FOR col IN
    SELECT table_schema AS s, table_name AS t FROM information_schema.columns
    WHERE table_schema IN ('core','crm','catalog','pos','qr','notify','inventory','finance','hr','loyalty')
      AND column_name = 'id' AND is_identity = 'YES'
  LOOP
    EXECUTE format(
      'SELECT setval(pg_get_serial_sequence(%L, ''id''), GREATEST(COALESCE((SELECT max(id) FROM %I.%I), 0), 1), (SELECT max(id) FROM %I.%I) IS NOT NULL)',
      col.s || '.' || col.t, col.s, col.t, col.s, col.t);
  END LOOP;

  DROP TABLE public._idmap;
END
$copy$;

-- ---- 6. proof: row counts, old vs new (every pair must be equal)
SELECT chk.old_table, chk.old_rows, chk.new_rows, CASE WHEN chk.old_rows = chk.new_rows THEN 'ok' ELSE 'DIFFERENT' END AS result
FROM (
  SELECT 'brands' AS old_table,   (SELECT count(*) FROM public.brands)   AS old_rows, (SELECT count(*) FROM core.brands)   AS new_rows UNION ALL
  SELECT 'outlets',               (SELECT count(*) FROM public.outlets),             (SELECT count(*) FROM core.outlets) UNION ALL
  SELECT 'users',                 (SELECT count(*) FROM public.users),               (SELECT count(*) FROM core.users) UNION ALL
  SELECT 'items',                 (SELECT count(*) FROM public.items),               (SELECT count(*) FROM catalog.items) UNION ALL
  SELECT 'dining_tables',         (SELECT count(*) FROM public.dining_tables),       (SELECT count(*) FROM catalog.dining_tables) UNION ALL
  SELECT 'orders',                (SELECT count(*) FROM public.orders),              (SELECT count(*) FROM pos.orders) UNION ALL
  SELECT 'order_items',           (SELECT count(*) FROM public.order_items),         (SELECT count(*) FROM pos.order_items) UNION ALL
  SELECT 'kots',                  (SELECT count(*) FROM public.kots),                (SELECT count(*) FROM pos.kots) UNION ALL
  SELECT 'bills',                 (SELECT count(*) FROM public.bills),               (SELECT count(*) FROM pos.bills) UNION ALL
  SELECT 'payments',              (SELECT count(*) FROM public.payments),            (SELECT count(*) FROM pos.payments) UNION ALL
  SELECT 'subscriptions',         (SELECT count(*) FROM public.subscriptions),       (SELECT count(*) FROM crm.subscriptions) UNION ALL
  SELECT 'leads',                 (SELECT count(*) FROM public.leads),               (SELECT count(*) FROM crm.leads)
) chk
ORDER BY 1;

COMMIT;
