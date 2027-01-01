DELETE FROM core.role_permissions WHERE permission_code IN ('bill.delete', 'bill.resequence');
DELETE FROM core.permissions WHERE code IN ('bill.delete', 'bill.resequence');

DROP TABLE IF EXISTS pos.bill_resequence_runs;
DROP TABLE IF EXISTS pos.bill_seq_counters;

DROP INDEX IF EXISTS pos.bills_order_active_uq;
CREATE UNIQUE INDEX bills_order_active_uq ON pos.bills(order_id) WHERE status <> 'void';

DROP INDEX IF EXISTS pos.bills_outlet_deleted_idx;
DROP INDEX IF EXISTS pos.bills_outlet_seq_uq;
ALTER TABLE pos.bills
    DROP COLUMN IF EXISTS delete_reason,
    DROP COLUMN IF EXISTS deleted_by,
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS bill_seq_no;

ALTER TABLE core.brands DROP COLUMN IF EXISTS bill_resequencing_enabled;
