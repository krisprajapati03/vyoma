-- =====================================================================
-- 000016 Bill deletion becomes a hard delete.
--
-- DeleteBill / DeleteBillsBulk now remove the pos.bills row outright instead of soft-deleting it.
-- pos.payments already cascades on pos.bills(id) (see 000004). loyalty.ledger did not, so deleting
-- a bill that had earned or redeemed loyalty points would have failed with a foreign key violation;
-- its bill_id FK is changed here to cascade too, so those ledger rows are removed along with the
-- bill, leaving no reference to it anywhere.
-- =====================================================================

DO $$
DECLARE
    c text;
BEGIN
    SELECT conname INTO c
    FROM pg_constraint
    WHERE conrelid = 'loyalty.ledger'::regclass
      AND confrelid = 'pos.bills'::regclass
      AND contype = 'f';
    IF c IS NOT NULL THEN
        EXECUTE format('ALTER TABLE loyalty.ledger DROP CONSTRAINT %I', c);
    END IF;
END $$;

ALTER TABLE loyalty.ledger
    ADD CONSTRAINT ledger_bill_id_fkey FOREIGN KEY (bill_id) REFERENCES pos.bills(id) ON DELETE CASCADE;
