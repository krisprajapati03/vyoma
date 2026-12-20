-- Takeaway surcharge: a fixed amount (paise) added to the price of every item on a takeaway order.
-- Items with no_takeaway_extra (for example extra pav and side dishes) are left at their normal price.
ALTER TABLE core.outlets ADD COLUMN takeaway_extra bigint NOT NULL DEFAULT 0 CHECK (takeaway_extra >= 0);
ALTER TABLE catalog.items ADD COLUMN no_takeaway_extra boolean NOT NULL DEFAULT false;
