-- =====================================================================
-- 000014 Bill deletion & automatic bill resequencing (backfill).
--
-- OFF by default for every restaurant. Only a CRM admin holding 'brands.bill_resequencing'
-- (super_admin only, see internal/crm/perms.go) may switch it on, one restaurant at a time.
--
-- The legal tax invoice number (pos.bills.invoice_no) is NEVER touched by this feature: it is
-- issued once in GenerateBill and stays fixed forever. bill_seq_no is a SEPARATE, purely internal
-- operational number that may be renumbered ("backfilled") after bills are deleted, so day-to-day
-- references stay a clean, gap-free sequence without ever rewriting a statutory record.
-- =====================================================================

ALTER TABLE core.brands ADD COLUMN bill_resequencing_enabled boolean NOT NULL DEFAULT false;

ALTER TABLE pos.bills
    ADD COLUMN bill_seq_no   int,                              -- internal operational number (NOT the invoice number)
    ADD COLUMN deleted_at    timestamptz,                      -- soft delete only: the row, invoice_no and totals stay forever
    ADD COLUMN deleted_by    bigint REFERENCES core.users(id),
    ADD COLUMN delete_reason text;

-- no two LIVE bills of the same outlet may share an operational number
CREATE UNIQUE INDEX bills_outlet_seq_uq ON pos.bills(outlet_id, bill_seq_no)
    WHERE deleted_at IS NULL AND status <> 'void' AND bill_seq_no IS NOT NULL;
CREATE INDEX bills_outlet_deleted_idx ON pos.bills(outlet_id) WHERE deleted_at IS NOT NULL;

-- a deleted bill must free its order for a fresh bill, the same way a void one already does
DROP INDEX pos.bills_order_active_uq;
CREATE UNIQUE INDEX bills_order_active_uq ON pos.bills(order_id) WHERE status <> 'void' AND deleted_at IS NULL;

-- running counter for bill_seq_no, per outlet, continuous (unlike the per-day order/kot counters)
CREATE TABLE pos.bill_seq_counters (
    outlet_id bigint PRIMARY KEY REFERENCES core.outlets(id) ON DELETE CASCADE,
    last      int    NOT NULL DEFAULT 0
);

-- one row per backfill run: a clear, separate operational history (core.audit_logs also gets an entry)
CREATE TABLE pos.bill_resequence_runs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    outlet_id   bigint NOT NULL REFERENCES core.outlets(id),
    run_by      bigint NOT NULL REFERENCES core.users(id),
    bills_count int    NOT NULL,                               -- live bills considered
    renumbered  int    NOT NULL,                                -- how many actually got a new number
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX bill_resequence_runs_outlet_idx ON pos.bill_resequence_runs(outlet_id, created_at DESC);

INSERT INTO core.permissions (code, description) VALUES
 ('bill.delete',     'Delete an eligible bill (only when the restaurant''s CRM administrator has turned on Bill Resequencing)'),
 ('bill.resequence', 'Preview and run bill resequencing (backfill) after bills are deleted');

-- owner only: deleting and renumbering bills is financially sensitive
INSERT INTO core.role_permissions (role_id, permission_code)
SELECT r.id, p.code FROM core.roles r, core.permissions p
WHERE r.code = 'owner' AND p.code IN ('bill.delete', 'bill.resequence');
