-- Makes every id counter continue AFTER the highest id already in the table.
-- Run it once in the Neon SQL editor (database "vyoma") if data was copied in with explicit ids and new rows
-- (KOT, QR order, ...) fail with "duplicate key value violates unique constraint ..._pkey".
-- Safe to run again: it only moves counters forward to max(id) and never touches your rows.
DO $fix$
DECLARE r record;
BEGIN
  FOR r IN
    SELECT table_schema AS s, table_name AS t FROM information_schema.columns
    WHERE table_schema IN ('core','crm','catalog','pos','qr','notify','inventory','finance','hr','loyalty')
      AND column_name = 'id' AND is_identity = 'YES'
  LOOP
    EXECUTE format(
      'SELECT setval(pg_get_serial_sequence(%L, ''id''), GREATEST(COALESCE((SELECT max(id) FROM %I.%I), 0), 1), (SELECT max(id) FROM %I.%I) IS NOT NULL)',
      r.s || '.' || r.t, r.s, r.t, r.s, r.t);
  END LOOP;
END
$fix$;
