-- Per-outlet switch for Takeaway orders.
--   false (default): takeaway works like dine-in: KOT to the kitchen first, bill after.
--   true: direct billing. No KOT goes to the kitchen; the cashier bills and takes payment straight away.
ALTER TABLE outlets ADD COLUMN takeaway_direct boolean NOT NULL DEFAULT false;
