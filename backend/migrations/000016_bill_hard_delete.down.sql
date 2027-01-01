ALTER TABLE loyalty.ledger DROP CONSTRAINT IF EXISTS ledger_bill_id_fkey;
ALTER TABLE loyalty.ledger ADD CONSTRAINT ledger_bill_id_fkey FOREIGN KEY (bill_id) REFERENCES pos.bills(id);
