-- Per-brand switch: show the quick "Cancel order" button on the POS table card.
-- Off for everybody; on for Galav Dairy Products only (more brands can be switched on later).
ALTER TABLE brands ADD COLUMN quick_cancel boolean NOT NULL DEFAULT false;
UPDATE brands SET quick_cancel = true WHERE name = 'Galav Dairy Products';
